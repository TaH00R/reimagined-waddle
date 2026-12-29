"""Decode untrusted images and isolate the subject."""
import io
import warnings

import numpy as np
from PIL import Image, ImageOps
from scipy import ndimage

from .config import Limits
from .errors import JobError

WORKING_SIDE = 1536


def decode(data: bytes, limits: Limits = Limits()) -> Image.Image:
    try:
        with warnings.catch_warnings():
            warnings.simplefilter("ignore", Image.DecompressionBombWarning)
            im = Image.open(io.BytesIO(data), formats=("JPEG", "PNG", "WEBP"))
        w, h = im.size
        if w * h > limits.max_pixels:
            raise JobError("image_too_large", f"{w}x{h}")
        if min(w, h) < limits.min_side:
            raise JobError("image_too_small", f"{w}x{h}")
        im.draft("RGB", (WORKING_SIDE, WORKING_SIDE))  # cheap JPEG downscale
        im = ImageOps.exif_transpose(im).convert("RGB")
    except JobError:
        raise
    except Exception as e:
        raise JobError("image_invalid", type(e).__name__) from e
    im.thumbnail((WORKING_SIDE, WORKING_SIDE), Image.LANCZOS)
    return im


class Segmenter:
    """Foreground matte from IS-Net, run on the CPU to save VRAM.

    Calls the ONNX model directly with the same preprocessing as rembg.
    """

    SIDE = 1024

    def __init__(self, model_dir):
        self._path = model_dir / "u2net" / "isnet-general-use.onnx"
        self._session = None

    def alpha(self, im: Image.Image) -> np.ndarray:
        if self._session is None:
            import onnxruntime as ort

            self._session = ort.InferenceSession(str(self._path), providers=["CPUExecutionProvider"])
        x = np.asarray(im.resize((self.SIDE, self.SIDE), Image.LANCZOS), dtype=np.float32)
        x = (x / max(float(x.max()), 1e-6) - 0.5).transpose(2, 0, 1)[None]
        y = self._session.run(None, {self._session.get_inputs()[0].name: x})[0][0, 0]
        # Scaling to the full range would turn noise into a subject.
        if y.max() < 0.5:
            raise JobError("subject_not_found", f"peak confidence {y.max():.2f}")
        y = (y - y.min()) / max(float(y.max() - y.min()), 1e-6)
        mask = Image.fromarray((y * 255).astype(np.uint8)).resize(im.size, Image.LANCZOS)
        return np.asarray(mask, dtype=np.float32) / 255.0


def keep_main_subject(alpha: np.ndarray) -> tuple[np.ndarray, dict]:
    """Keep the largest connected region; reject masks that cannot be a subject."""
    solid = alpha > 0.5
    labels, n = ndimage.label(solid)
    if n == 0:
        raise JobError("subject_not_found")
    sizes = np.bincount(labels.ravel())[1:]
    main = labels == (int(sizes.argmax()) + 1)
    coverage = float(main.mean())
    if coverage < 0.01:
        raise JobError("subject_not_found", f"coverage {coverage:.4f}")
    if coverage > 0.95:
        raise JobError("subject_not_separated", f"coverage {coverage:.4f}")
    edge = np.concatenate([main[0], main[-1], main[:, 0], main[:, -1]])
    soft = ndimage.binary_dilation(main, iterations=3)
    stats = {
        "mask_coverage": round(coverage, 4),
        "mask_main_region_share": round(float(sizes.max() / sizes.sum()), 4),
        # A subject cut off by the frame reconstructs with missing parts.
        "mask_border_contact": round(float(edge.mean()), 4),
    }
    return np.where(soft, alpha, 0.0), stats


def compose(im: Image.Image, alpha: np.ndarray, ratio: float) -> tuple[Image.Image, np.ndarray]:
    """Crop to the subject and centre it on the neutral grey TripoSR expects."""
    ys, xs = np.where(alpha > 0.5)
    y0, y1, x0, x1 = ys.min(), ys.max() + 1, xs.min(), xs.max() + 1
    rgb = np.asarray(im, dtype=np.float32)[y0:y1, x0:x1] / 255.0
    a = alpha[y0:y1, x0:x1]
    side = int(round(max(a.shape) / ratio))
    canvas = np.full((side, side, 3), 0.5, dtype=np.float32)
    mask = np.zeros((side, side), dtype=bool)
    oy, ox = (side - a.shape[0]) // 2, (side - a.shape[1]) // 2
    sl = np.s_[oy : oy + a.shape[0], ox : ox + a.shape[1]]
    canvas[sl] = rgb * a[..., None] + 0.5 * (1 - a[..., None])
    mask[sl] = a > 0.5
    return Image.fromarray((canvas * 255).round().astype(np.uint8)), mask
