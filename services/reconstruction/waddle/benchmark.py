"""Measure the baseline on the fixed image set in data/fixtures/benchmark.json.

Failures are part of the result and are written to the report.
"""
import argparse
import json
import os
import platform
import statistics
import subprocess
import time
from importlib.metadata import version
from pathlib import Path

from PIL import Image, ImageDraw

from . import pipeline
from .adapters import load_adapter
from .config import MODEL_VERSION, PIPELINE_VERSION, REPO_ROOT, MeshConfig, asset_root, model_dir
from .errors import JobError
from .fetch import download
from .imaging import Segmenter
from .preview import render
from .weights import verify


def hardware(device):
    out = {"platform": platform.platform(), "python": platform.python_version(),
           "torch": version("torch"), "transformers": version("transformers"), "device": device}
    cpu = [l.split(":", 1)[1].strip() for l in open("/proc/cpuinfo") if l.startswith("model name")] if os.path.exists("/proc/cpuinfo") else []
    if cpu:
        out["cpu"] = cpu[0]
    if device == "cuda":
        out["gpu"] = subprocess.run(["nvidia-smi", "--query-gpu=name,memory.total,driver_version", "--format=csv,noheader"],
                                    capture_output=True, text=True).stdout.strip()
    return out


def quantile(xs, q):
    return statistics.quantiles(xs, n=100, method="inclusive")[q - 1] if len(xs) > 1 else xs[0]


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--device", choices=["cuda", "cpu"])
    p.add_argument("--mc-resolution", type=int, default=MeshConfig.mc_resolution)
    p.add_argument("--limit", type=int)
    p.add_argument("--out", type=Path, default=asset_root() / "benchmark")
    args = p.parse_args()
    items = json.loads((REPO_ROOT / "data/fixtures/benchmark.json").read_text())["images"][: args.limit]
    args.out.mkdir(parents=True, exist_ok=True)
    cache = asset_root() / "benchmark-inputs"
    cache.mkdir(parents=True, exist_ok=True)

    verify(model_dir())
    t = time.perf_counter()
    adapter = load_adapter("triposr", model_dir(), args.device)
    load_s = time.perf_counter() - t
    seg = Segmenter(model_dir())
    cfg = MeshConfig(mc_resolution=args.mc_resolution)
    rows, sheet = [], []
    for n, it in enumerate(items):
        f = cache / it["sha256"]
        if not f.exists():
            f.write_bytes(download(it["url"], it["sha256"]))
            time.sleep(1)
        row = {k: it[k] for k in ("taxon_id", "name", "group", "title")}
        kept = {}
        try:
            r = pipeline.run(f.read_bytes(), adapter, seg, cfg=cfg, keep=kept)
            row |= {"ok": True, "warm": n > 0} | r.metrics
            (args.out / f"{it['sha256'][:16]}.glb").write_bytes(r.glb)
            views = [kept["input"].resize((240, 240))] + [render(r.glb, a, 240) for a in (0, 60, 90, 180)]
            sheet.append((it["name"], views))
        except JobError as e:
            row |= {"ok": False, "error": str(e)}
            sheet.append((f"{it['name']}: {e.code}", []))
        rows.append(row)
        print(json.dumps(row), flush=True)

    good = [r for r in rows if r["ok"]]
    warm = [r["total_seconds"] for r in good if r["warm"]] or [r["total_seconds"] for r in good]
    summary = {
        "model_version": MODEL_VERSION, "pipeline_version": PIPELINE_VERSION, "mc_resolution": args.mc_resolution,
        "hardware": hardware(adapter.device), "images": len(rows), "succeeded": len(good),
        "model_load_seconds": round(load_s, 2),
        "first_image_seconds": rows[0].get("total_seconds"),
    }
    if good:
        summary |= {
            "warm_p50_seconds": round(quantile(warm, 50), 2), "warm_p95_seconds": round(quantile(warm, 95), 2),
            "peak_vram_mib": round(max(r["peak_vram_bytes"] or 0 for r in good) / 2**20) or None,
            "median_glb_bytes": int(statistics.median(r["glb_bytes"] for r in good)),
            "median_silhouette_iou": round(statistics.median(r["silhouette_iou"] for r in good), 3),
        }
    (args.out / "results.json").write_text(json.dumps({"summary": summary, "results": rows}, indent=1))
    page = Image.new("RGB", (1200, 262 * len(sheet)), "#04121f")
    draw = ImageDraw.Draw(page)
    for i, (label, views) in enumerate(sheet):
        draw.text((6, 262 * i + 4), label, fill="white")
        for j, v in enumerate(views):
            page.paste(v, (240 * j, 262 * i + 20))
    page.save(args.out / "sheet.jpg", quality=88)
    print(json.dumps(summary, indent=1))


if __name__ == "__main__":
    main()
