"""Reconstruction backends. An adapter returns real geometry or raises."""
from dataclasses import dataclass
from typing import Callable, Protocol

import numpy as np
import trimesh
from PIL import Image

from .config import MODEL_VERSION, MeshConfig
from .errors import JobError


@dataclass
class RawReconstruction:
    mesh: trimesh.Trimesh  # model frame: z up, camera on +x
    color_at: Callable[[np.ndarray], np.ndarray]  # (n, 3) positions -> rgb in [0, 1]


class Adapter(Protocol):
    model_version: str
    device: str

    def reconstruct(self, image: Image.Image, cfg: MeshConfig) -> RawReconstruction: ...

    def peak_vram_bytes(self) -> int | None: ...


class TripoSRAdapter:
    model_version = MODEL_VERSION

    def __init__(self, model_dir, device: str | None = None):
        import torch
        from tsr.system import TSR

        self.torch = torch
        self.device = device or ("cuda" if torch.cuda.is_available() else "cpu")
        self.model = TSR.from_pretrained(str(model_dir / "triposr"), "config.yaml", "model.ckpt")
        self.model.eval().to(self.device)

    def reconstruct(self, image, cfg):
        torch = self.torch
        if self.device == "cuda":
            torch.cuda.reset_peak_memory_stats()
        self.model.renderer.set_chunk_size(cfg.chunk_size)
        try:
            with torch.inference_mode():
                code = self.model([image], device=self.device)
                if self.device == "cuda":
                    torch.cuda.empty_cache()
                (mesh,) = self.model.extract_mesh(
                    code, False, resolution=cfg.mc_resolution, threshold=cfg.density_threshold
                )
        except torch.cuda.OutOfMemoryError as e:
            torch.cuda.empty_cache()
            raise JobError("gpu_out_of_memory", retryable=True) from e
        except ValueError as e:
            if "empty_isosurface" in str(e):
                raise JobError("mesh_empty") from e
            raise

        def color_at(xyz: np.ndarray) -> np.ndarray:
            with torch.inference_mode():
                q = torch.from_numpy(xyz).to(self.device)
                return self.model.renderer.query_triplane(self.model.decoder, q, code[0])["color"].float().cpu().numpy()

        return RawReconstruction(mesh, color_at)

    def peak_vram_bytes(self):
        return int(self.torch.cuda.max_memory_allocated()) if self.device == "cuda" else None


def load_adapter(name: str, model_dir, device=None) -> Adapter:
    if name == "triposr":
        return TripoSRAdapter(model_dir, device)
    raise ValueError(f"unknown RECONSTRUCTION_BACKEND {name!r}")
