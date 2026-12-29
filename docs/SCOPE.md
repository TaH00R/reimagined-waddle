# Product scope

## Mission
Make aquatic animal biodiversity discoverable through trustworthy scientific records and immersive 3D visualization. Support the widest feasible catalogue of described aquatic animals, including marine, freshwater, estuarine, amphibious and aquatic life stages where the inclusion criteria are documented. Never claim exhaustive coverage; new species are described, classifications change and source coverage varies.

## Core experience
- Cinematic underwater landing, with lightweight static fallback.
- Search common names, scientific names, synonyms and taxonomic groups; filters for habitat, geography, depth, conservation, body type and asset availability.
- Species profiles with taxonomy, sourced descriptions, size, diet, habitat, distributions, conservation status and references. Missing values remain unknown.
- Interactive orbit/pan/zoom model viewer, fullscreen, wireframe, texture toggle, scale reference, anatomical labels where evidence exists, optional animation, accessible photo alternative.
- On-demand 3D generation from licensed photographs with job status, coarse preview, final optimized GLB, versioning and cache reuse. No simulation of progress.
- Distinct labels: verified specimen scan, human-authored model, AI reconstruction, photo only. Never imply generated anatomy is an actual scientific observation.
- Explore ocean habitats and depth zones in 3D, then look up encountered organisms. Include freshwater environments.
- Globe with documented occurrence points and clearly labeled sampling gaps; do not infer full range from observations alone.
- Browse taxonomic tree, trophic relationships, relative size comparisons, curated collections, and extinct taxa where reliable sources exist.
- Optional user image upload and identification with ranked predictions, uncertainty and deletion controls.
- Optional virtual aquarium and educational ecosystem simulation, labeled as simplified simulation.

## Release 1 acceptance
- At least 500 imported accepted animal taxa from permitted sources, with deduplicated source IDs and provenance; at least 25 carefully reviewed profile pages.
- At least 20 generated/tested species spanning fish, sharks and at least one invertebrate morphology; report failures rather than silently substituting.
- Search, filtering, real viewer and functional end-to-end reconstruction job.
- User can revisit a saved model without rerunning inference.
- Model and data attribution visible; license compliance checks and deletion workflow.
- Responsive desktop/mobile UI and keyboard navigation; reduced motion support.
- Reproducible local setup, tests and benchmark report; no hardcoded demo claims.

## Non-goals for v1
A 3D model for every species, verified anatomical reconstruction from arbitrary photos, live global animal tracking, biologically exact animation, or training a foundation model from scratch.

## Design direction
Deep navy water, soft cyan illumination, subtle typography, restrained interfaces. Provide a generous full-width species viewer rather than cards everywhere. Use realistic licensed specimen photography and scans; do not pass generated images off as documentation. Avoid gratuitous motion and fullscreen GPU effects on low-end devices.
