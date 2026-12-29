# Implementation roadmap

## Status, 29 December 2026

| Phase | State | Evidence and gaps |
| --- | --- | --- |
| 0 Risk spike | Done | TripoSR runs on an RTX 4050; 24 of 24 images gave a valid GLB, with quality failures listed in [BENCHMARK.md](BENCHMARK.md). |
| 1 Catalogue | Done | 859 accepted species, 1,094 photos, 78,624 occurrence points. Resumable import, synonym search, `make audit` passes. |
| 2 Vertical slice | Done | One button to a cached model, tested in a browser against the real worker. Retries, cancellation, lost workers and bad input are tested. |
| 3 Atlas v1 | Mostly | See below. |
| 4 Ocean explorer | Started | The home page is a scrolling dive through 29 animals at their median sampled depth. There is no 3D world, taxonomy tree, food web or comparison view. |
| 5 Research, 6 Extensions | Not started | |

Release 1 criteria still open:
- **25 carefully reviewed profiles.** None have been reviewed. This needs a person with subject knowledge.
- **Freshwater coverage.** 243 species are flagged freshwater, 163 of them with no recorded marine or brackish use. 167 come from GBIF, which has no depth, body size or Red List data in this import, so those fields read “Unknown”.
- **Diet.** WoRMS gives it for 13 species. The rest show “Unknown”.
- **Geography filter and anatomical labels** are not built.
- **Photo suitability.** Every photo has been screened automatically, and those that passed were then checked on contact sheets by an AI assistant, not a biologist. Animals that merely look odd from the side may still pass.
- **Read-only site.** `make pages` exports a snapshot for GitHub Pages. It cannot build models and must be exported again by hand.

## Phase 0 — Risk spike
Install baseline in isolated Python environment; run licensed fish images and non-fish examples; measure runtime, peak memory, GLB quality and licenses. Select compatible versions from actual tests. Gate: reproducible report, at least one real model opens in viewer, explicit failure handling.

## Phase 1 — Catalogue foundation
Initialize Go API, database migrations, REST contract, source adapters and provenance. Import a small real test dataset and build searchable browse/profile pages. Gate: retryable imports, synonym resolution, data license audit, integration tests.

## Phase 2 — Full vertical slice
Implement worker leasing/retries, image preprocessing, reconstruction adapter, asset storage, GLB viewer and real status events. Gate: one-button generation and cached second visit; invalid input and worker failures tested.

## Phase 3 — Atlas v1
Scale catalogue; improve responsive UI, depth/habitat filters, attribution and species detail. Review representative 3D outputs; document quality and unknown fields. Gate: release criteria in scope.

## Phase 4 — Ocean explorer
Build performant world with streaming zones, camera controls, habitat scenes, species encounters and photo fallback. Add map, taxonomy tree, food webs and comparison view. Gate: meaningful and accurate labels, tested mobile and desktop performance.

## Phase 5 — Research
Build licensed dataset manifest, train domain adaptation, evaluate held-out species, optimize and publish Waddle3D model card. Replace baseline only if measured improvement justifies it.

## Phase 6 — Optional extensions
Species recognition, aquarium, collections, classroom experiences, offline browsing and contributor moderation.

At each phase: implement working code, run tests, update docs, commit coherent changes, record unresolved issues. Do not pretend later phases are complete. Prioritize real vertical functionality over placeholder pages.
