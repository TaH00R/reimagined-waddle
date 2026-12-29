"""The running API must return documents that satisfy contracts/*.json."""
import json
import os
from pathlib import Path

import httpx
import jsonschema
import pytest

API = os.environ.get("CONTRACT_API_URL")
pytestmark = pytest.mark.skipif(not API, reason="CONTRACT_API_URL is not set")
CONTRACTS = Path(__file__).resolve().parents[3] / "contracts"


def check(name, doc):
    schema = json.loads((CONTRACTS / name).read_text())
    jsonschema.Draft202012Validator(schema, format_checker=jsonschema.FormatChecker()).validate(doc)


def test_assets_and_jobs_match_contracts():
    items = httpx.get(f"{API}/v1/species", params={"has_model": "true", "limit": 100}).json()["items"]
    if not items:
        pytest.skip("no models yet")
    for s in items:
        for a in httpx.get(f"{API}/v1/species/{s['id']}/assets").json()["items"]:
            check("asset.schema.json", a)
            r = httpx.get(API + a["url"])
            assert r.content[:4] == b"glTF" and len(r.content) == a["bytes"]
    with __import__("psycopg").connect(os.environ["DATABASE_URL"]) as db:
        ids = [i for (i,) in db.execute("SELECT id FROM job")]
    for i in ids:
        check("job.schema.json", httpx.get(f"{API}/v1/jobs/{i}").json())
