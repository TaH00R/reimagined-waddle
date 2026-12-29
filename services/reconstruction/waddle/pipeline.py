"""Image bytes in, validated GLB and measured metrics out."""
import time
from dataclasses import dataclass
from typing import Callable

from . import imaging, meshops
from .config import PIPELINE_VERSION, Limits, MeshConfig


@dataclass
class Result:
    glb: bytes
    metrics: dict


def run(data: bytes, adapter, segmenter, on_stage: Callable[[str], None] = lambda s: None,
        cfg: MeshConfig = MeshConfig(), limits: Limits = Limits(), keep: dict | None = None) -> Result:
    """on_stage is called as each stage really starts; it may raise JobCancelled."""
    seconds: dict[str, float] = {}
    current = [None, 0.0]

    def stage(name):
        now = time.perf_counter()
        if current[0]:
            seconds[current[0]] = round(now - current[1], 3)
        current[:] = [name, now]
        if name:
            on_stage(name)

    stage("segmenting")
    im = imaging.decode(data, limits)
    alpha, mask_stats = imaging.keep_main_subject(segmenter.alpha(im))
    composed, mask = imaging.compose(im, alpha, cfg.foreground_ratio)

    stage("reconstructing")
    raw = adapter.reconstruct(composed, cfg)
    raw_faces = len(raw.mesh.faces)
    mesh = meshops.simplify(meshops.clean(raw.mesh), cfg.target_faces)

    stage("texturing")
    mesh = meshops.bake_texture(mesh, raw.color_at, cfg.texture_size)
    vram = adapter.peak_vram_bytes()

    stage("exporting")
    mesh = meshops.to_gltf_frame(mesh)
    glb = meshops.export_glb(mesh, {
        "kind": "ai_reconstruction",
        "model_version": adapter.model_version,
        "pipeline_version": PIPELINE_VERSION,
        "scale": "unknown",
        "notice": "AI reconstruction from one photograph. Unseen surfaces are invented.",
    })

    stage("validating")
    metrics = meshops.validate_glb(glb, limits)
    metrics["silhouette_iou"] = round(meshops.silhouette_iou(mesh, mask), 4)
    stage(None)

    metrics |= mask_stats
    metrics |= {"raw_faces": raw_faces, "stage_seconds": seconds,
                "total_seconds": round(sum(seconds.values()), 3),
                "device": adapter.device, "peak_vram_bytes": vram}
    if keep is not None:
        keep["input"] = composed
    return Result(glb, metrics)
