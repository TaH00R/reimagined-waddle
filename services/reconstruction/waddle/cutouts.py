"""Cut animals out of their photos for the ocean page.

`--candidates` proposes animals per depth band and draws a contact sheet to
review by eye. Without it, the reviewed list in data/ocean.json is built.
"""
import argparse
import io
import json
import os
from pathlib import Path

import numpy as np
import psycopg
from PIL import Image, ImageDraw
from psycopg.rows import dict_row
from scipy import ndimage

from .config import REPO_ROOT, asset_root, model_dir
from .errors import JobError
from .imaging import Segmenter, decode, keep_main_subject
from .photos import fetch

LIST = REPO_ROOT / "data" / "ocean.json"
SIDE = 720
BANDS = [0, 5, 15, 30, 60, 100, 200, 400, 700, 1000, 1500, 11000]

CANDIDATES = """
WITH d AS (SELECT taxon_id, percentile_cont(0.5) WITHIN GROUP (ORDER BY depth_m) AS depth
           FROM occurrence WHERE depth_m IS NOT NULL GROUP BY 1 HAVING count(*) >= 5),
b AS (SELECT d.*, width_bucket(depth, %(bands)s::float8[]) AS band FROM d),
r AS (SELECT t.id AS taxon_id, t.accepted_name AS name, b.band, b.depth, m.sha1, m.thumb_uri,
        row_number() OVER (PARTITION BY b.band, t.body_group ORDER BY t.prominence DESC, m.position) AS g, t.prominence
      FROM b JOIN taxon t ON t.id = b.taxon_id JOIN media m ON m.taxon_id = t.id
      WHERE m.withdrawn_at IS NULL AND m.width > 960)
SELECT * FROM (SELECT *, row_number() OVER (PARTITION BY band ORDER BY g, prominence DESC) AS n FROM r) q
WHERE n <= %(per)s ORDER BY band, n
"""


def cut(data: bytes, seg: Segmenter) -> tuple[Image.Image, dict]:
    im = decode(data)
    alpha, stats = keep_main_subject(seg.alpha(im))
    # Pull the edge in by a pixel so no halo of the old background is left.
    alpha = ndimage.gaussian_filter(ndimage.grey_erosion(alpha, size=3), 0.7)
    ys, xs = np.where(alpha > 0.05)
    box = (int(xs.min()), int(ys.min()), int(xs.max()) + 1, int(ys.max()) + 1)
    out = im.convert("RGBA")
    out.putalpha(Image.fromarray((alpha * 255).astype(np.uint8)))
    out = out.crop(box)
    out.thumbnail((SIDE, SIDE), Image.LANCZOS)
    return out, stats


def candidates(db, seg, out: Path, per: int):
    cells = []
    for r in db.execute(CANDIDATES, {"bands": BANDS, "per": per}).fetchall():
        try:
            im, st = cut(fetch(r["thumb_uri"]), seg)
        except JobError as e:
            print(r["name"], e, flush=True)
            continue
        if st["mask_border_contact"] > 0.01 or st["mask_main_region_share"] < 0.85:
            continue
        r["depth"] = round(r["depth"])
        cells.append((r, im))
    page = Image.new("RGB", (8 * 200, (len(cells) + 7) // 8 * 180), "#0b3a57")
    draw = ImageDraw.Draw(page)
    for i, (r, im) in enumerate(cells):
        im = im.copy()
        im.thumbnail((190, 150))
        x, y = i % 8 * 200, i // 8 * 180
        page.paste(im, (x + 5, y + 22), im)
        draw.text((x + 4, y + 4), f"{i} {r['name'][:22]} {r['depth']}m", fill="white")
    page.save(out / "candidates.png")
    (out / "candidates.json").write_text(json.dumps([{k: r[k] for k in ("taxon_id", "name", "sha1", "depth")} for r, _ in cells], indent=1))
    print(len(cells), "candidates", out / "candidates.png")


def build(db, seg):
    root = asset_root()
    (root / "cutouts").mkdir(parents=True, exist_ok=True)
    wanted = json.loads(LIST.read_text())["animals"]
    for it in wanted:
        m = db.execute("SELECT id, thumb_uri FROM media WHERE taxon_id = %s AND sha1 = %s AND withdrawn_at IS NULL",
                       (it["taxon_id"], it["sha1"])).fetchone()
        if m is None:
            print("not in the catalogue:", it["name"])
            continue
        im, _ = cut(fetch(m["thumb_uri"]), seg)
        if it.get("flip"):
            im = im.transpose(Image.FLIP_LEFT_RIGHT)
        buf = io.BytesIO()
        im.save(buf, "WEBP", quality=82, method=6)
        uri = f"cutouts/{m['id']}.webp"
        tmp = root / (uri + ".tmp")
        tmp.write_bytes(buf.getvalue())
        os.replace(tmp, root / uri)
        db.execute("""INSERT INTO cutout (media_id, uri, width, height, illustration) VALUES (%s, %s, %s, %s, %s)
                      ON CONFLICT (media_id) DO UPDATE SET width = EXCLUDED.width, height = EXCLUDED.height,
                        illustration = EXCLUDED.illustration""",
                   (m["id"], uri, *im.size, it.get("illustration", False)))
    keep = [i["sha1"] for i in wanted]
    for r in db.execute("""DELETE FROM cutout c USING media m WHERE m.id = c.media_id AND NOT m.sha1 = ANY (%s)
                           RETURNING c.uri""", (keep,)).fetchall():
        (root / r["uri"]).unlink(missing_ok=True)
    print("cutouts:", db.execute("SELECT count(*) AS n FROM cutout").fetchone()["n"])


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--candidates", type=Path, metavar="DIR")
    p.add_argument("--per-band", type=int, default=13)
    a = p.parse_args()
    seg = Segmenter(model_dir())
    with psycopg.connect(os.environ["DATABASE_URL"], autocommit=True, row_factory=dict_row) as db:
        if a.candidates:
            candidates(db, seg, a.candidates, a.per_band)
        else:
            build(db, seg)


if __name__ == "__main__":
    main()
