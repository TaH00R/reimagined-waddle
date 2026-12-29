"""Judge which photos are likely to make a usable model.

The mask shows when an animal touches the frame, splits into pieces or cannot be
found. It cannot tell a group from one animal, so data/photo-review.json holds
verdicts made by eye, and those win. Screening only orders and explains photos;
it never blocks a reconstruction.
"""
import argparse
import json
import os
from collections import deque
from concurrent.futures import ThreadPoolExecutor
from itertools import islice
from pathlib import Path

import psycopg
from PIL import Image, ImageDraw
from psycopg.rows import dict_row
from psycopg.types.json import Jsonb

from .config import REPO_ROOT, model_dir
from .errors import JobError
from .imaging import Segmenter, decode, keep_main_subject
from .photos import fetch

REVIEW = REPO_ROOT / "data" / "photo-review.json"


def judge(stats: dict) -> str:
    if stats["mask_border_contact"] > 0.004:
        return "cropped"
    if stats["mask_main_region_share"] < 0.9:
        return "several"
    if stats["mask_coverage"] < 0.03:
        return "unclear"
    return "ok"


def screen(db, seg, limit):
    rows = db.execute("SELECT id, thumb_uri FROM media WHERE screening IS NULL AND withdrawn_at IS NULL ORDER BY id LIMIT %s", (limit,)).fetchall()
    todo, waiting = iter(rows), deque()
    with ThreadPoolExecutor(1) as pool:  # one polite download at a time, ahead of the CPU work
        while True:
            for r in islice(todo, 24 - len(waiting)):
                waiting.append((r, pool.submit(fetch, r["thumb_uri"])))
            if not waiting:
                return
            r, f = waiting.popleft()
            try:
                _, stats = keep_main_subject(seg.alpha(decode(f.result())))
                verdict = judge(stats)
            except JobError as e:
                if e.retryable:
                    print("skipped for now:", r["id"], e, flush=True)
                    continue
                stats, verdict = {"error": e.code}, "unclear"
            db.execute("UPDATE media SET screening = %s, suitability = %s WHERE id = %s", (Jsonb(stats), verdict, r["id"]))


def apply_review(db):
    if REVIEW.exists():
        for verdict, hashes in json.loads(REVIEW.read_text())["verdicts"].items():
            db.execute("UPDATE media SET suitability = %s WHERE sha1 = ANY (%s)", (verdict, hashes))


def sheets(db, out: Path, after: int):
    """Contact sheets of photos that passed, numbered by media id."""
    rows = db.execute("SELECT id, thumb_uri FROM media WHERE suitability = 'ok' AND id > %s ORDER BY id", (after,)).fetchall()
    for n in range(0, len(rows), 80):
        page = Image.new("RGB", (1600, 1240), "#222")
        draw = ImageDraw.Draw(page)
        for i, r in enumerate(rows[n : n + 80]):
            im = decode(fetch(r["thumb_uri"]))
            im.thumbnail((156, 138))
            page.paste(im, (i % 10 * 160 + 2, i // 10 * 155 + 14))
            draw.text((i % 10 * 160 + 3, i // 10 * 155 + 1), str(r["id"]), fill="white")
        page.save(out / f"review{n // 80:02d}.png")
    print(len(rows), "photos to review")


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--limit", type=int, default=100_000)
    p.add_argument("--sheets", type=Path, metavar="DIR", help="draw contact sheets instead of screening")
    p.add_argument("--after", type=int, default=0, help="with --sheets: only media ids above this")
    a = p.parse_args()
    with psycopg.connect(os.environ["DATABASE_URL"], autocommit=True, row_factory=dict_row) as db:
        if a.sheets:
            return sheets(db, a.sheets, a.after)
        screen(db, Segmenter(model_dir()), a.limit)
        apply_review(db)
        for r in db.execute("SELECT suitability, count(*) AS n FROM media GROUP BY 1 ORDER BY 2 DESC"):
            print(r["suitability"], r["n"])


if __name__ == "__main__":
    main()
