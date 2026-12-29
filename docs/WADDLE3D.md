# Waddle3D research plan

## Objective
Generate plausible, useful, textured and rotatable aquatic animal assets from one or more licensed reference images. Scientific accuracy requires independent validation. Reconstructing unseen surfaces is inherently ambiguous and single-image models may hallucinate fins, body thickness or texture.

## Baseline before research
1. Build a deterministic job pipeline with a model adapter returning actual mesh + metrics.
2. Evaluate TripoSR (https://github.com/VAST-AI-Research/TripoSR) locally. Its published default is approximately 6 GB VRAM; timing on an A100 does not predict RTX 4050 performance. Measure peak VRAM and end-to-end latency on available hardware. Lower resolution, serialize jobs, benchmark CPU fallback; avoid promising real-time.
3. Compare higher-quality alternatives on suitable hardware if needed (e.g. Hunyuan3D-2.1, verify license and requirements).
4. Normalize coordinate system, orientation and scale; use known size only when sourced. Validate mesh bounds, finite vertices, UVs/textures, degenerate geometry, self-intersections where practical, and file budgets. Export GLB.
5. Stream actual job stages. Generate a preview only if genuinely supported; otherwise display reference photo and stage. Cache successful assets.
6. Never treat unrelated photos of different individuals as calibrated multiview images. Use multiview reconstruction with known or estimated camera poses and consistent specimen; use heterogeneous species photos as conditioning, not as matched views.

## Domain-specific model (research phase)
- Image encoder: pretrained ViT or CNN; compare small models.
- Taxonomy conditioning: learned embedding with unknown-category handling; ablate to detect taxonomy bias.
- Shape representation: compare triplanes + SDF/occupancy against template deformation.
- Geometry decoder: predict implicit field or template deformation; extract via marching cubes where appropriate.
- Appearance: UV texture or vertex color prediction; differentiable rendering for refinement.
- Anatomy priors: symmetry only when applicable; fins, tentacles, shells and body-class-specific landmarks; do not enforce fish priors on other animals.
- Optional motion: separate rigging module with per-family swimming patterns; keep non-riggable models static.

## Data
Collect legally permitted 3D assets with recorded licenses, source IDs and specimen metadata; render synthetic multiview images with Blender under variable cameras, lighting, backgrounds, underwater appearance and occlusion. Keep real photos for external evaluation. Store manifests and hashes, not unlicensed image dumps in git. Split by specimen and species, with a held-out family split to measure out-of-distribution performance. Audit source overlap and duplicates before splitting.

## Experiments
E0: baseline single-image reconstruction on a fixed diverse benchmark.
E1: segmentation and preprocessing ablation.
E2: synthetic domain adaptation (fine-tune lightweight parameters first).
E3: taxonomy and morphology priors.
E4: multi-view conditioning and texture refinement.
E5: compression / GPU-memory optimization.

Measure Chamfer distance, normal consistency, silhouette IoU, texture/image similarity and topology defects only where suitable reference data exists. Report per-morphology failures and human review of anatomical landmarks. Log inference time, cold vs warm, p50/p95, GPU/CPU hardware, memory, mesh faces and GLB size. No fabricated metrics. Target a usable preview within seconds only after evidence supports it; cache hits should be ordinary static asset loads. Publish model card and limitations plus reproducible configs, not unsupported accuracy claims.
