Vendored from https://github.com/VAST-AI-Research/TripoSR at commit
107cefdc244c39106fa830359024f6a2f1c78871 (MIT, see LICENSE).

Local changes, each marked `WADDLE PATCH` where code was replaced:
- `models/isosurface.py`: scikit-image marching cubes instead of torchmcubes.
- `models/tokenizers/image.py`: ViT config built locally, no Hugging Face request.
- `system.py`: local weights only, loaded with `weights_only=True`.
- `utils.py`, `bake_texture.py`: unused rembg/imageio/moderngl helpers removed.
