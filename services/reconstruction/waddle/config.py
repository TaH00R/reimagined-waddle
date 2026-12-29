"""Versions, budgets and paths. Changing a version invalidates cached assets."""
import os
from dataclasses import dataclass
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[3]

TRIPOSR_REVISION = "5b521936b01fbe1890f6f9baed0254ab6351c04a"
MODEL_VERSION = f"triposr@{TRIPOSR_REVISION[:12]}"
# Bump when preprocessing, meshing, texturing or export output changes.
PIPELINE_VERSION = "1"

WEIGHTS = {
    # path under the model directory: (url, sha256)
    "triposr/config.yaml": (
        f"https://huggingface.co/stabilityai/TripoSR/resolve/{TRIPOSR_REVISION}/config.yaml",
        "74ca708ce086bf68e97709ea6b3d91f14717921c04691e84043f0eb8fcc68e62",
    ),
    "triposr/model.ckpt": (
        f"https://huggingface.co/stabilityai/TripoSR/resolve/{TRIPOSR_REVISION}/model.ckpt",
        "429e2c6b22a0923967459de24d67f05962b235f79cde6b032aa7ed2ffcd970ee",
    ),
    "u2net/isnet-general-use.onnx": (
        "https://github.com/danielgatis/rembg/releases/download/v0.0.0/isnet-general-use.onnx",
        "60920e99c45464f2ba57bee2ad08c919a52bbf852739e96947fbb4358c0d964a",
    ),
}

# Wikimedia asks automated clients to use standard thumbnail sizes, and refuses
# them originals. A file narrower than the thumbnail is served from "upload".
ALLOWED_IMAGE_HOSTS = frozenset({"thumb.wikimedia.org", "upload.wikimedia.org"})


@dataclass(frozen=True)
class Limits:
    max_download_bytes: int = 30 * 1024 * 1024
    download_timeout_s: float = 60.0
    max_pixels: int = 80_000_000
    min_side: int = 256
    max_glb_bytes: int = 12 * 1024 * 1024


@dataclass(frozen=True)
class MeshConfig:
    mc_resolution: int = 256
    density_threshold: float = 25.0
    chunk_size: int = 8192
    target_faces: int = 20_000
    texture_size: int = 1024
    foreground_ratio: float = 0.85


def asset_root() -> Path:
    root = Path(os.environ.get("ASSET_ROOT", "./artifacts"))
    return root if root.is_absolute() else (REPO_ROOT / root).resolve()


def model_dir() -> Path:
    return Path(os.environ.get("MODEL_DIR", str(REPO_ROOT / "artifacts" / "models")))
