# Baseline benchmark: TripoSR on aquatic animals

Measured 29 December 2026. Reproduce with:

```sh
cd services/reconstruction && PYTHONPATH=.:vendor .venv/bin/python -m waddle.benchmark
```

It writes models, `results.json` and a contact sheet to `artifacts/benchmark/`.

## Setup

- TripoSR weights at revision `5b521936b01f` (MIT), marching cubes at 256³, 20,000 faces, 1024 px texture.
- IS-Net `isnet-general-use` segmentation on the CPU.
- RTX 4050 Laptop GPU (6 GB), Core i5-13420H, 16 GB RAM, PyTorch 2.16. The machine was in ordinary use with most of its swap full, so treat the times as typical and not best-case.
- 24 openly licensed Commons photos, one per species, across 12 groups. Photos were taken as the catalogue ranks them. None were chosen for looking good, and none were replaced after a bad result.

## Speed and size

| Measure | GPU |
| --- | --- |
| Produced a valid GLB | 24 of 24 |
| Load the model | 9.0 s |
| First image | 7.1 s |
| Later images, p50 / p95 | 6.0 s / 7.0 s |
| Peak VRAM allocated by PyTorch | 2,370 MiB |
| GLB size, median | 0.8 MB |

One image on the CPU alone took 40.6 s and 4.4 GB of RAM (a single run). With 40,000 faces instead of 20,000, three test images took 8.5 to 16.0 s instead of 4.9 to 6.8 s, mostly in UV unwrapping.

## Quality

“Valid” means the file is well formed: finite, textured, within size limits. It says nothing about resemblance. The median silhouette overlap with the input photo was 0.83. That measure compares only the photographed side, and it is pessimistic for thin limbs because both outlines are scaled to their own bounding box.

I (Claude, the coding agent that built this) looked at each result from four sides. This is not a review by a biologist.

| Result | Species |
| --- | --- |
| Recognisable from every side | hammerhead, whale shark, lobster, shore crab, starfish, sea urchin, bluefin tuna, green turtle, nautilus, eagle ray |
| Recognisable, with a part missing because the photo or mask cut it off | great white (tail), bottlenose dolphin (tail), horseshoe crab (tail), octopus (arms) |
| Front is fair, hidden side is wrong | sunfish (hollow back), moon jelly (opaque cone), cuttlefish, lionfish (swollen), giant clam (hole through the body) |
| Failed: the mask was wrong | coelacanth (most of the body lost), Moorish idol (black bands lost, tail detached) |
| Failed: several animals fused into one | California sea lions, orcas, manatee with a second animal attached |

## What this means

- Side views of single, opaque, compact animals work. Groups, transparent animals and cropped photos don't.
- Automatic checks did not catch any of the failures above. The numbers cannot stand in for a person looking, so every model stays labelled as an AI reconstruction.
- Choosing the photo matters more than any setting here. The next useful step is to mark which photos show one whole animal.
- Not tried: Hunyuan3D or other models, and comparison with real scans. No Chamfer distance or anatomical accuracy is reported, because there is no reference geometry.
