"""Clean, simplify, texture, validate and export meshes."""
import io

import numpy as np
import trimesh
from PIL import Image, ImageDraw
from scipy import ndimage

from .config import Limits
from .errors import JobError


def clean(mesh: trimesh.Trimesh) -> trimesh.Trimesh:
    """Drop degenerate faces and floating fragments; make faces point outwards."""
    if not np.isfinite(mesh.vertices).all():
        raise JobError("mesh_invalid", "non-finite vertices")
    mesh.update_faces(mesh.nondegenerate_faces())
    mesh.remove_unreferenced_vertices()
    parts = trimesh.graph.connected_components(mesh.face_adjacency, nodes=np.arange(len(mesh.faces)))
    if not len(parts):
        raise JobError("mesh_invalid", "empty")
    biggest = max(len(p) for p in parts)
    keep = np.concatenate([p for p in parts if len(p) >= 0.05 * biggest])
    mesh = mesh.submesh([keep], append=True, repair=False)
    if mesh.volume < 0:
        mesh.invert()
    return mesh


def simplify(mesh: trimesh.Trimesh, target_faces: int) -> trimesh.Trimesh:
    if len(mesh.faces) <= target_faces:
        return mesh
    import fast_simplification

    v, f = fast_simplification.simplify(
        mesh.vertices.astype(np.float32), mesh.faces.astype(np.int32),
        target_reduction=1 - target_faces / len(mesh.faces),
    )
    out = trimesh.Trimesh(v, f, process=True)
    out.update_faces(out.nondegenerate_faces())
    out.remove_unreferenced_vertices()
    return out


def rasterize_uv(uv: np.ndarray, faces: np.ndarray, pos: np.ndarray, size: int):
    """Return (rows, cols, xyz) for texels covered by a triangle."""
    px = np.stack([uv[:, 0] * size - 0.5, (1 - uv[:, 1]) * size - 0.5], axis=1)
    tri = px[faces]
    lo = np.clip(np.floor(tri.min(1)).astype(np.int64), 0, size - 1)
    hi = np.clip(np.ceil(tri.max(1)).astype(np.int64), 0, size - 1)
    wh = hi - lo + 1
    n = wh.prod(1)
    tid = np.repeat(np.arange(len(faces)), n)
    local = np.arange(n.sum()) - np.repeat(np.cumsum(n) - n, n)
    x = lo[tid, 0] + local % wh[tid, 0]
    y = lo[tid, 1] + local // wh[tid, 0]
    a, b, c = tri[tid, 0], tri[tid, 1], tri[tid, 2]
    d = (b[:, 1] - c[:, 1]) * (a[:, 0] - c[:, 0]) + (c[:, 0] - b[:, 0]) * (a[:, 1] - c[:, 1])
    ok = np.abs(d) > 1e-12
    d = np.where(ok, d, 1.0)
    w0 = ((b[:, 1] - c[:, 1]) * (x - c[:, 0]) + (c[:, 0] - b[:, 0]) * (y - c[:, 1])) / d
    w1 = ((c[:, 1] - a[:, 1]) * (x - c[:, 0]) + (a[:, 0] - c[:, 0]) * (y - c[:, 1])) / d
    w = np.stack([w0, w1, 1 - w0 - w1], axis=1)
    inside = ok & (w >= -1e-6).all(1)
    xyz = (pos[faces[tid[inside]]] * w[inside][..., None]).sum(1)
    return y[inside], x[inside], xyz


def bake_texture(mesh: trimesh.Trimesh, color_fn, size: int) -> trimesh.Trimesh:
    """Unwrap with xatlas and sample color_fn(xyz)->rgb[0,1] at each texel."""
    import xatlas

    atlas = xatlas.Atlas()
    atlas.add_mesh(mesh.vertices.astype(np.float32), mesh.faces.astype(np.uint32), mesh.vertex_normals.astype(np.float32))
    pack = xatlas.PackOptions()
    pack.resolution = size
    pack.padding = 3
    pack.bilinear = True
    chart = xatlas.ChartOptions()
    chart.max_iterations = 1
    atlas.generate(chart_options=chart, pack_options=pack)
    vmap, faces, uv = atlas[0]
    pos = np.asarray(mesh.vertices)[vmap]
    r, c, xyz = rasterize_uv(uv, faces.astype(np.int64), pos, size)
    image = np.zeros((size, size, 3), dtype=np.float32)
    empty = np.ones((size, size), dtype=bool)
    image[r, c] = color_fn(xyz.astype(np.float32))
    empty[r, c] = False
    # Extend colours past chart edges so mipmaps do not pick up black seams.
    nearest = ndimage.distance_transform_edt(empty, return_distances=False, return_indices=True)
    image = image[tuple(nearest)]
    buf = io.BytesIO()
    Image.fromarray((image.clip(0, 1) * 255).round().astype(np.uint8)).save(buf, "JPEG", quality=90)
    buf.seek(0)
    material = trimesh.visual.material.PBRMaterial(
        baseColorTexture=Image.open(buf), metallicFactor=0.0, roughnessFactor=0.7
    )
    return trimesh.Trimesh(
        pos, faces, vertex_normals=np.asarray(mesh.vertex_normals)[vmap], process=False,
        visual=trimesh.visual.TextureVisuals(uv=uv, material=material),
    )


def to_gltf_frame(mesh: trimesh.Trimesh) -> trimesh.Trimesh:
    """Model frame (z up, camera on +x) to glTF (y up, camera on +z), unit extent."""
    m = np.eye(4)
    m[:3, :3] = [[0, 1, 0], [0, 0, 1], [1, 0, 0]]
    lo, hi = mesh.bounds
    extent = float((hi - lo).max())
    if not extent > 0:
        raise JobError("mesh_invalid", "zero extent")
    t = np.eye(4)
    t[:3, 3] = -(lo + hi) / 2
    s = np.diag([1 / extent] * 3 + [1.0])
    mesh.apply_transform(m @ s @ t)
    return mesh


def silhouette_iou(mesh: trimesh.Trimesh, mask: np.ndarray, size: int = 256) -> float:
    """Front-view agreement with the input mask, both fitted to their own box.

    This checks only the photographed side. It says nothing about hidden anatomy.
    """
    def fit(points_wh):
        return (size - 1) / max(points_wh)

    p = np.asarray(mesh.vertices)[:, :2] * [1, -1]
    p = p - p.min(0)
    p = p * fit(p.max(0))
    im = Image.new("1", (size, size))
    draw = ImageDraw.Draw(im)
    for t in p[np.asarray(mesh.faces)]:
        draw.polygon([tuple(q) for q in t], fill=1)
    ys, xs = np.where(mask)
    crop = mask[ys.min() : ys.max() + 1, xs.min() : xs.max() + 1]
    k = fit((crop.shape[1], crop.shape[0]))
    ref = Image.new("1", (size, size))
    ref.paste(Image.fromarray(crop).resize((max(1, round(crop.shape[1] * k)), max(1, round(crop.shape[0] * k)))))
    a, b = np.asarray(im), np.asarray(ref)
    return float((a & b).sum() / max(1, (a | b).sum()))


def export_glb(mesh: trimesh.Trimesh, extras: dict) -> bytes:
    scene = trimesh.Scene(mesh)
    scene.metadata.update(extras)
    return scene.export(file_type="glb")


def validate_glb(data: bytes, limits: Limits = Limits()) -> dict:
    """Reload the exported bytes and check what a viewer will actually receive."""
    if len(data) > limits.max_glb_bytes:
        raise JobError("mesh_invalid", f"glb is {len(data)} bytes")
    try:
        scene = trimesh.load(io.BytesIO(data), file_type="glb", process=False)
        (mesh,) = scene.geometry.values()
    except Exception as e:
        raise JobError("mesh_invalid", f"reload: {type(e).__name__}") from e
    v, f = np.asarray(mesh.vertices), np.asarray(mesh.faces)
    if len(f) < 200:
        raise JobError("mesh_invalid", f"only {len(f)} faces")
    if not np.isfinite(v).all() or np.abs(v).max() > 1.0:
        raise JobError("mesh_invalid", "bounds")
    if f.min() < 0 or f.max() >= len(v):
        raise JobError("mesh_invalid", "indices")
    uv = getattr(mesh.visual, "uv", None)
    if uv is None or not np.isfinite(uv).all() or uv.min() < -1e-3 or uv.max() > 1.001:
        raise JobError("mesh_invalid", "uv")
    tex = mesh.visual.material.baseColorTexture
    if tex is None:
        raise JobError("mesh_invalid", "texture")
    welded = trimesh.Trimesh(v, f, process=True)
    ext = mesh.extents
    return {
        "faces": int(len(f)),
        "vertices": int(len(v)),
        "glb_bytes": len(data),
        "texture_size": tex.size[0],
        "watertight": bool(welded.is_watertight),
        "components": int(welded.body_count),
        "extent_xyz": [round(float(e), 4) for e in ext],
    }
