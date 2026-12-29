"""Small orthographic renderer for contact sheets. Not used by the worker."""
import io

import numpy as np
import trimesh
from PIL import Image


def render(glb: bytes, azimuth: float, size: int = 320) -> Image.Image:
    """View a GLB from azimuth degrees; 0 is the photographed side."""
    (m,) = trimesh.load(io.BytesIO(glb), file_type="glb", process=False).geometry.values()
    a = np.radians(-azimuth)
    rot = np.array([[np.cos(a), 0, np.sin(a)], [0, 1, 0], [-np.sin(a), 0, np.cos(a)]])
    v = np.asarray(m.vertices) @ rot.T
    f, uv = np.asarray(m.faces), np.asarray(m.visual.uv)
    tex = np.asarray(m.visual.material.baseColorTexture.convert("RGB"), dtype=np.float32) / 255
    normal = np.cross(v[f[:, 1]] - v[f[:, 0]], v[f[:, 2]] - v[f[:, 0]])
    normal /= np.linalg.norm(normal, axis=1, keepdims=True) + 1e-12
    shade = 0.45 + 0.55 * np.clip(normal @ [0.35, 0.6, 0.72], 0, 1)
    p = np.stack([(v[:, 0] * 0.92 + 0.5) * size, (0.5 - v[:, 1] * 0.92) * size], 1)
    tri = p[f]
    lo = np.clip(np.floor(tri.min(1)).astype(int), 0, size - 1)
    wh = np.clip(np.ceil(tri.max(1)).astype(int), 0, size - 1) - lo + 1
    n = wh.prod(1)
    t = np.repeat(np.arange(len(f)), n)
    k = np.arange(n.sum()) - np.repeat(np.cumsum(n) - n, n)
    x, y = lo[t, 0] + k % wh[t, 0], lo[t, 1] + k // wh[t, 0]
    A, B, C = tri[t, 0], tri[t, 1], tri[t, 2]
    d = (B[:, 1] - C[:, 1]) * (A[:, 0] - C[:, 0]) + (C[:, 0] - B[:, 0]) * (A[:, 1] - C[:, 1])
    d = np.where(np.abs(d) < 1e-9, np.inf, d)
    w0 = ((B[:, 1] - C[:, 1]) * (x + .5 - C[:, 0]) + (C[:, 0] - B[:, 0]) * (y + .5 - C[:, 1])) / d
    w1 = ((C[:, 1] - A[:, 1]) * (x + .5 - C[:, 0]) + (A[:, 0] - C[:, 0]) * (y + .5 - C[:, 1])) / d
    w = np.stack([w0, w1, 1 - w0 - w1], 1)
    ok = (w >= 0).all(1) & np.isfinite(d)
    t, x, y, w = t[ok], x[ok], y[ok], w[ok]
    order = np.argsort((v[f[t], 2] * w).sum(1), kind="stable")  # painter's order, nearest last
    t, x, y, w = t[order], x[order], y[order], w[order]
    q = (uv[f[t]] * w[..., None]).sum(1)
    s = tex.shape[0]
    rgb = tex[np.clip(((1 - q[:, 1]) * s).astype(int), 0, s - 1), np.clip((q[:, 0] * s).astype(int), 0, s - 1)]
    out = np.full((size, size, 3), [0.05, 0.16, 0.25], dtype=np.float32)
    out[y, x] = rgb * shade[t, None]
    return Image.fromarray((out.clip(0, 1) * 255).astype(np.uint8))
