"""Pipeline tests with an analytic shape in place of the neural model."""
import io

import numpy as np
import pytest
import trimesh
from PIL import Image, ImageDraw

from waddle import imaging, meshops, pipeline
from waddle.adapters import RawReconstruction
from waddle.config import Limits, MeshConfig
from waddle.errors import JobError

CFG = MeshConfig(target_faces=3000, texture_size=256)


def photo(size=(640, 480)):
    im = Image.new("RGB", size, (20, 60, 90))
    ImageDraw.Draw(im).ellipse([size[0] * .2, size[1] * .35, size[0] * .8, size[1] * .65], fill=(240, 120, 20))
    b = io.BytesIO()
    im.save(b, "JPEG")
    return b.getvalue()


class ColourSegmenter:
    def alpha(self, im):
        return (np.asarray(im)[..., 0] > 130).astype(np.float32)


class EllipsoidAdapter:
    """Test double. Wide along y (image x), thin along x; red where z > 0."""
    model_version = "test-double"
    device = "cpu"

    def reconstruct(self, image, cfg):
        m = trimesh.creation.icosphere(subdivisions=5)
        m.apply_scale([0.15, 0.6, 0.15 * 144 / 144])
        return RawReconstruction(m, lambda p: np.stack([p[:, 2] > 0, p[:, 2] <= 0, 0 * p[:, 0]], 1).astype(np.float32))

    def peak_vram_bytes(self):
        return None


def test_run_reports_stages_in_order_and_exports_valid_glb():
    seen = []
    r = pipeline.run(photo(), EllipsoidAdapter(), ColourSegmenter(), seen.append, CFG)
    assert seen == ["segmenting", "reconstructing", "texturing", "exporting", "validating"]
    assert r.glb[:4] == b"glTF"
    assert r.metrics["faces"] <= 3100 and r.metrics["watertight"] and r.metrics["components"] == 1
    # y (image x) is the long axis, so x is longest after the change of frame.
    assert r.metrics["extent_xyz"][0] == pytest.approx(1, abs=1e-3)
    assert set(r.metrics["stage_seconds"]) == set(seen)


def test_texture_orientation_survives_export():
    r = pipeline.run(photo(), EllipsoidAdapter(), ColourSegmenter(), cfg=CFG)
    (m,) = trimesh.load(io.BytesIO(r.glb), file_type="glb", process=False).geometry.values()
    tex = np.asarray(m.visual.material.baseColorTexture.convert("RGB")).astype(int)
    n = tex.shape[0]
    cols = np.clip((m.visual.uv[:, 0] * n).astype(int), 0, n - 1)
    rows = np.clip(((1 - m.visual.uv[:, 1]) * n).astype(int), 0, n - 1)
    rgb = tex[rows, cols]
    top, bottom = m.vertices[:, 1] > 0.05, m.vertices[:, 1] < -0.05
    assert (rgb[top, 0] > rgb[top, 1]).mean() > 0.98
    assert (rgb[bottom, 1] > rgb[bottom, 0]).mean() > 0.98


def test_cancellation_from_stage_callback_stops_work():
    class Stop(Exception):
        pass

    def cb(s):
        if s == "reconstructing":
            raise Stop

    with pytest.raises(Stop):
        pipeline.run(photo(), EllipsoidAdapter(), ColourSegmenter(), cb, CFG)


@pytest.mark.parametrize("data,code", [
    (b"not an image", "image_invalid"), (photo()[:500], "image_invalid"), (photo((100, 100)), "image_too_small"),
])
def test_bad_images(data, code):
    with pytest.raises(JobError) as e:
        pipeline.run(data, EllipsoidAdapter(), ColourSegmenter(), cfg=CFG)
    assert e.value.code == code


def test_pixel_limit():
    with pytest.raises(JobError, match="image_too_large"):
        imaging.decode(photo(), Limits(max_pixels=1000))


@pytest.mark.parametrize("fill,code", [(0.0, "subject_not_found"), (1.0, "subject_not_separated")])
def test_unusable_masks(fill, code):
    with pytest.raises(JobError) as e:
        imaging.keep_main_subject(np.full((50, 50), fill, np.float32))
    assert e.value.code == code


def test_only_largest_subject_is_kept():
    a = np.zeros((100, 100), np.float32)
    a[10:60, 10:60] = 1
    a[80:90, 80:90] = 1
    kept, stats = imaging.keep_main_subject(a)
    assert kept[85, 85] == 0 and kept[30, 30] == 1
    assert stats["mask_main_region_share"] < 1


def test_clean_removes_floaters_and_fixes_winding():
    m = trimesh.util.concatenate([
        trimesh.creation.icosphere(subdivisions=4),
        trimesh.creation.icosphere(subdivisions=0, radius=0.05).apply_translation([3, 0, 0]),
    ])
    m.invert()
    out = meshops.clean(m)
    assert out.body_count == 1 and out.volume > 0


def test_validate_rejects_garbage_and_tiny_meshes():
    for data in (b"glTFgarbage", trimesh.Scene(trimesh.creation.box()).export(file_type="glb")):
        with pytest.raises(JobError, match="mesh_invalid"):
            meshops.validate_glb(data)
