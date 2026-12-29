"""Worker tests against real PostgreSQL, in a throwaway database."""
import os
import secrets
from pathlib import Path

import psycopg
import pytest
from psycopg.conninfo import make_conninfo

from waddle.config import PIPELINE_VERSION
from waddle.errors import JobError
from waddle.pipeline import Result
from waddle.worker import Settings, Worker

ADMIN = os.environ.get("TEST_DATABASE_URL")
pytestmark = pytest.mark.skipif(not ADMIN, reason="TEST_DATABASE_URL is not set")
MIGRATIONS = Path(__file__).resolve().parents[2] / "api/internal/db/migrations"


class Adapter:
    model_version = "test@1"
    device = "cpu"


@pytest.fixture(scope="module")
def dsn():
    name = "waddle_test_" + secrets.token_hex(4)
    with psycopg.connect(ADMIN, autocommit=True) as c:
        c.execute(f"CREATE DATABASE {name}")
    d = make_conninfo(ADMIN, dbname=name)
    with psycopg.connect(d) as c:
        for f in sorted(MIGRATIONS.glob("*.sql")):
            c.execute(f.read_text())
        c.execute("""INSERT INTO source (provider, record_id, url, retrieved_at, license, attribution)
                     VALUES ('test', 'r1', 'https://example.org/r1', now(), 'CC BY 4.0', 'A. Author')""")
        c.execute("INSERT INTO taxon (id, accepted_name, rank, status, source_id) VALUES ('t:1', 'Testus', 'Species', 'accepted', 1)")
        c.execute("""INSERT INTO media (taxon_id, title, sha1, uri, thumb_uri, width, height, bytes, mime, license, attribution, source_id)
                     VALUES ('t:1', 'x', 'abc', 'https://upload.wikimedia.org/x', '', 1, 1, 1, 'image/jpeg', 'CC BY 4.0', 'A. Author', 1)""")
    yield d
    with psycopg.connect(ADMIN, autocommit=True) as c:
        c.execute(f"DROP DATABASE {name} WITH (FORCE)")


@pytest.fixture
def db(dsn):
    with psycopg.connect(dsn, autocommit=True) as c:
        c.execute("DELETE FROM job")
        c.execute("DELETE FROM asset")
        c.execute("UPDATE media SET withdrawn_at = NULL")
        yield c


def add(db, id="j1", key="k1", attempts=3, model="test@1"):
    db.execute("""INSERT INTO job (id, taxon_id, media_id, cache_key, model_version, pipeline_version, max_attempts)
                  VALUES (%s, 't:1', 1, %s, %s, %s, %s)""", (id, key, model, PIPELINE_VERSION, attempts))


def row(db, id="j1"):
    return db.execute("SELECT status, stage, error_code, attempts, asset_id FROM job WHERE id = %s", (id,)).fetchone()


def good(data, adapter, segmenter, on_stage):
    for s in ("segmenting", "reconstructing"):
        on_stage(s)
    return Result(b"glTF" + data, {"total_seconds": 1})


def make(dsn, tmp_path, run=good, fetch=lambda u, s: b"data", **kw):
    return Worker(Settings(dsn, tmp_path, **({"backoff_s": 0} | kw)), Adapter(), None, fetch, run)


def raises(e):
    def f(*a):
        raise e
    return f


def test_success_stores_asset_with_provenance(dsn, db, tmp_path):
    add(db)
    w = make(dsn, tmp_path)
    assert w.step() and not w.step()
    status, stage, err, _, asset = row(db)
    assert (status, stage, err) == ("succeeded", "complete", None)
    uri, prov = db.execute("SELECT uri, provenance FROM asset WHERE id = %s", (asset,)).fetchone()
    assert (tmp_path / uri).read_bytes() == b"glTFdata"
    assert prov["license"] == "CC BY 4.0" and prov["sources"][0]["attribution"] == "A. Author"


def test_retryable_failure_retries_then_fails(dsn, db, tmp_path):
    add(db, attempts=2)
    w = make(dsn, tmp_path, fetch=raises(JobError("source_unavailable", retryable=True)))
    w.step()
    assert row(db)[:4] == ("queued", "queued", None, 1)
    w.step()
    assert row(db)[:4] == ("failed", "failed", "source_unavailable", 2)


def test_permanent_failure_does_not_retry(dsn, db, tmp_path):
    add(db)
    make(dsn, tmp_path, run=raises(JobError("subject_not_found"))).step()
    assert row(db)[:4] == ("failed", "failed", "subject_not_found", 1)


def test_unexpected_exception_is_contained(dsn, db, tmp_path):
    add(db, attempts=1)
    make(dsn, tmp_path, run=raises(RuntimeError("secret detail"))).step()
    assert row(db)[2] == "internal"


def test_cancel_during_run_leaves_nothing_behind(dsn, db, tmp_path):
    add(db)

    def run(data, a, s, on_stage):
        on_stage("segmenting")
        db.execute("UPDATE job SET status = 'cancelled', stage = 'cancelled', lease_owner = NULL")
        return Result(b"glTF", {})

    make(dsn, tmp_path, run=run).step()
    assert row(db)[0] == "cancelled"
    assert db.execute("SELECT count(*) FROM asset").fetchone()[0] == 0
    assert not list(tmp_path.rglob("*.glb"))


def test_expired_lease_is_taken_over_and_old_worker_loses(dsn, db, tmp_path):
    add(db)
    second = make(dsn, tmp_path)

    def run(data, a, s, on_stage):
        db.execute("UPDATE job SET lease_until = now() - interval '1 second'")
        assert second.step()  # another worker finishes the job first
        return Result(b"glTFlate", {})

    make(dsn, tmp_path, run=run).step()
    assert row(db)[0] == "succeeded" and row(db)[3] == 2
    assert [p.read_bytes() for p in tmp_path.rglob("*.glb")] == [b"glTFdata"]


def test_live_lease_is_not_stolen_but_heartbeat_extends_it(dsn, db, tmp_path):
    add(db)
    a, b = make(dsn, tmp_path), make(dsn, tmp_path)

    def run(data, ad, s, on_stage):
        assert not b.step()
        db.execute("UPDATE job SET lease_until = now() + interval '1 second'")
        a.beat(a.db)
        assert db.execute("SELECT lease_until > now() + interval '30 seconds' FROM job").fetchone()[0]
        return Result(b"glTF", {})

    a.run_pipeline = run
    a.step()
    assert row(db)[0] == "succeeded"


def test_lost_worker_with_no_attempts_left_fails(dsn, db, tmp_path):
    add(db, attempts=1)
    db.execute("UPDATE job SET status = 'running', attempts = 1, lease_owner = 'gone', lease_until = now() - interval '1 second'")
    assert not make(dsn, tmp_path).step()
    assert row(db)[2] == "worker_lost"


def test_old_version_jobs_are_failed_not_run(dsn, db, tmp_path):
    add(db, model="test@0")
    assert not make(dsn, tmp_path).step()
    assert row(db)[2] == "version_superseded"


def test_withdrawn_source_is_not_used(dsn, db, tmp_path):
    add(db)
    db.execute("UPDATE media SET withdrawn_at = now()")
    make(dsn, tmp_path, fetch=raises(AssertionError("must not download"))).step()
    assert row(db)[2] == "source_withdrawn"
