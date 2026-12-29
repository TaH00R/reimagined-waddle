"""Durable job worker: claim, reconstruct, store, complete.

Jobs live in PostgreSQL. A claim holds a lease that a background thread renews;
if the worker dies the lease expires and another worker takes the job.
"""
import argparse
import hashlib
import logging
import os
import secrets
import signal
import socket
import threading
import time
from dataclasses import dataclass
from pathlib import Path

import psycopg
from psycopg.rows import dict_row
from psycopg.types.json import Jsonb

from . import pipeline
from .config import PIPELINE_VERSION, asset_root, model_dir
from .errors import JobCancelled, JobError
from .fetch import download

log = logging.getLogger("waddle.worker")

CLAIM = """
UPDATE job SET status = 'running', stage = 'retrieving', attempts = attempts + 1,
       lease_owner = %(me)s, lease_until = now() + %(lease)s * interval '1 second',
       started_at = now()
WHERE id = (
    SELECT id FROM job
    WHERE model_version = %(model)s AND pipeline_version = %(pipeline)s
      AND ((status = 'queued' AND run_after <= now())
           OR (status = 'running' AND lease_until < now() AND attempts < max_attempts))
    ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1)
RETURNING id, taxon_id, media_id, cache_key, attempts, max_attempts
"""

# Jobs no worker of this version can finish.
SWEEP = """
UPDATE job SET status = 'failed', stage = 'failed', finished_at = now(), lease_owner = NULL, lease_until = NULL,
       error_code = CASE WHEN status = 'running' THEN 'worker_lost' ELSE 'version_superseded' END
WHERE (status = 'running' AND lease_until < now() AND attempts >= max_attempts)
   OR (status = 'queued' AND (model_version, pipeline_version) <> (%(model)s, %(pipeline)s))
"""


@dataclass
class Settings:
    dsn: str
    root: Path
    lease_s: float = 60
    backoff_s: float = 15
    poll_s: float = 1


class Worker:
    def __init__(self, settings, adapter, segmenter, fetch=download, run=pipeline.run):
        self.s, self.adapter, self.segmenter = settings, adapter, segmenter
        self.fetch, self.run_pipeline = fetch, run
        self.id = f"{socket.gethostname()}-{os.getpid()}-{secrets.token_hex(3)}"
        self.stop = threading.Event()
        self.db = psycopg.connect(settings.dsn, autocommit=True, row_factory=dict_row)
        self.keys = {"me": self.id, "lease": settings.lease_s,
                     "model": adapter.model_version, "pipeline": PIPELINE_VERSION}

    # --- liveness ---

    def beat(self, db):
        db.execute(
            """INSERT INTO worker (id, model_version, pipeline_version, device)
               VALUES (%(me)s, %(model)s, %(pipeline)s, %(device)s)
               ON CONFLICT (id) DO UPDATE SET last_seen = now()""",
            self.keys | {"device": self.adapter.device})
        db.execute("""UPDATE job SET lease_until = now() + %(lease)s * interval '1 second'
                      WHERE lease_owner = %(me)s AND status = 'running'""", self.keys)

    def heartbeat(self):
        while not self.stop.is_set():
            try:
                with psycopg.connect(self.s.dsn, autocommit=True) as db:
                    while True:
                        self.beat(db)
                        if self.stop.wait(self.s.lease_s / 4):
                            return
            except psycopg.Error as e:
                log.warning("heartbeat failed: %s", e)
                self.stop.wait(2)

    # --- jobs ---

    def set_stage(self, job_id, stage):
        """Record a stage that has really begun. Fails if the job is no longer ours."""
        cur = self.db.execute(
            "UPDATE job SET stage = %s WHERE id = %s AND lease_owner = %s AND status = 'running'",
            (stage, job_id, self.id))
        if cur.rowcount != 1:
            raise JobCancelled(job_id)

    def step(self) -> bool:
        """Process at most one job. Returns whether there was one."""
        self.db.execute(SWEEP, self.keys)
        job = self.db.execute(CLAIM, self.keys).fetchone()
        if job is None:
            return False
        log.info("job %s attempt %s", job["id"], job["attempts"])
        try:
            self.process(job)
        except JobCancelled:
            log.info("job %s cancelled", job["id"])
        except JobError as e:
            self.fail(job, e.code, str(e), e.retryable)
        except psycopg.Error:
            raise
        except Exception:
            log.exception("job %s crashed", job["id"])
            self.fail(job, "internal", "unexpected error", True)
        return True

    def fail(self, job, code, detail, retryable):
        retry = retryable and job["attempts"] < job["max_attempts"]
        log.warning("job %s %s: %s", job["id"], "will retry" if retry else "failed", detail)
        if retry:
            sql = """UPDATE job SET status = 'queued', stage = 'queued', lease_owner = NULL, lease_until = NULL,
                     run_after = now() + %(wait)s * interval '1 second'
                     WHERE id = %(id)s AND lease_owner = %(me)s AND status = 'running'"""
        else:
            sql = """UPDATE job SET status = 'failed', stage = 'failed', error_code = %(code)s, finished_at = now(),
                     lease_owner = NULL, lease_until = NULL
                     WHERE id = %(id)s AND lease_owner = %(me)s AND status = 'running'"""
        self.db.execute(sql, {"id": job["id"], "me": self.id, "code": code,
                              "wait": self.s.backoff_s * 2 ** (job["attempts"] - 1)})

    def process(self, job):
        media = self.db.execute(
            """SELECT m.*, s.record_id, s.url AS page_url FROM media m JOIN source s ON s.id = m.source_id
               WHERE m.id = %s AND m.withdrawn_at IS NULL""", (job["media_id"],)).fetchone()
        if media is None:
            raise JobError("source_withdrawn")
        data = self.fetch(media["thumb_uri"], media["sha256"])
        self.db.execute("UPDATE media SET sha256 = %s WHERE id = %s", (hashlib.sha256(data).hexdigest(), media["id"]))
        result = self.run_pipeline(data, self.adapter, self.segmenter, lambda s: self.set_stage(job["id"], s))
        self.finish(job, media, result)

    def finish(self, job, media, result):
        sha = hashlib.sha256(result.glb).hexdigest()
        asset_id = "asset_" + secrets.token_hex(12)
        uri = f"models/{sha[:2]}/{asset_id}.glb"
        path = self.s.root / uri
        path.parent.mkdir(parents=True, exist_ok=True)
        tmp = path.with_suffix(".tmp")
        with open(tmp, "wb") as f:
            f.write(result.glb)
            f.flush()
            os.fsync(f.fileno())
        os.replace(tmp, path)
        provenance = {
            # A model adapted from a share-alike photograph carries its licence.
            "license": media["license"],
            "sources": [{"record_id": media["record_id"], "license": media["license"],
                         "attribution": media["attribution"], "url": media["page_url"]}],
        }
        try:
            with self.db.transaction():
                # Check the lease first: a worker that lost it must not write.
                held = self.db.execute(
                    "SELECT 1 FROM job WHERE id = %s AND lease_owner = %s AND status = 'running' FOR UPDATE",
                    (job["id"], self.id)).fetchone()
                if held is None:
                    raise JobCancelled(job["id"])
                self.db.execute(
                    """INSERT INTO asset (id, taxon_id, kind, format, input_ids, provenance, model_version,
                         pipeline_version, cache_key, status, uri, sha256, bytes, metrics)
                       VALUES (%s, %s, 'ai_reconstruction', 'glb', %s, %s, %s, %s, %s, 'ready', %s, %s, %s, %s)""",
                    (asset_id, job["taxon_id"], [media["id"]], Jsonb(provenance), self.adapter.model_version,
                     PIPELINE_VERSION, job["cache_key"], uri, sha, len(result.glb), Jsonb(result.metrics)))
                self.db.execute(
                    """UPDATE job SET status = 'succeeded', stage = 'complete', asset_id = %s, finished_at = now(),
                         lease_owner = NULL, lease_until = NULL
                       WHERE id = %s""", (asset_id, job["id"]))
        except BaseException:
            path.unlink(missing_ok=True)
            raise
        log.info("job %s complete in %ss", job["id"], result.metrics.get("total_seconds"))

    def run_forever(self, drain=False):
        beat = threading.Thread(target=self.heartbeat, daemon=True)
        beat.start()
        while not self.stop.is_set():
            try:
                if not self.step():
                    if drain:
                        break
                    self.stop.wait(self.s.poll_s)
            except psycopg.OperationalError as e:
                log.warning("database unavailable: %s", e)
                self.stop.wait(3)
                try:
                    self.db = psycopg.connect(self.s.dsn, autocommit=True, row_factory=dict_row)
                except psycopg.Error:
                    pass
        self.stop.set()
        beat.join(timeout=5)


def main():
    p = argparse.ArgumentParser(description="Reconstruction worker")
    p.add_argument("--device", choices=["cuda", "cpu"], help="default: cuda when available")
    p.add_argument("--drain", action="store_true", help="exit when no job is ready")
    args = p.parse_args()
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(message)s")
    logging.getLogger("httpx").setLevel(logging.WARNING)
    from .adapters import load_adapter
    from .imaging import Segmenter
    from .weights import verify

    verify(model_dir())
    start = time.perf_counter()
    adapter = load_adapter(os.environ.get("RECONSTRUCTION_BACKEND", "triposr"), model_dir(), args.device)
    log.info("model ready on %s in %.1fs", adapter.device, time.perf_counter() - start)
    w = Worker(Settings(os.environ["DATABASE_URL"], asset_root()), adapter, Segmenter(model_dir()))
    for s in (signal.SIGINT, signal.SIGTERM):
        signal.signal(s, lambda *_: w.stop.set())  # finish the current job, then exit
    w.run_forever(args.drain)


if __name__ == "__main__":
    main()
