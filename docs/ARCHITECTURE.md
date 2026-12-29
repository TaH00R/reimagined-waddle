# Architecture

## Proposed stack
- Web: Next.js/TypeScript, React Three Fiber/Three.js, GLB/glTF, accessible HTML controls.
- API: Go HTTP service, OpenAPI contract, PostgreSQL/PostGIS.
- Reconstruction: Python/PyTorch worker, uv-managed environment, CUDA optional, model adapter.
- Search: PostgreSQL full-text and trigram initially; Meilisearch only when profiling justifies it.
- Jobs: durable PostgreSQL job table with lease and SKIP LOCKED initially. Add Redis only if justified.
- Files: S3-compatible object storage (local filesystem adapter for development).
- Local development: Docker Compose for API/database, native CUDA worker with isolated environment. No credentials in git.

## Flow
Browser -> Go API -> PostgreSQL catalogue + job queue.
Worker claims job -> resolves vetted inputs -> downloads under limits -> segments -> reconstructs -> validates -> simplifies -> exports GLB -> stores artifact and metadata -> completes job.
Browser polls or subscribes through SSE -> receives stage updates and signed/authorized model URL -> renders.
Cache key: canonical taxon ID + input content hashes + model version + preprocessing/config version + pipeline version. Never reuse across mismatched licenses/access scope.

## Data ingestion
Potential sources (verify current API terms, redistribution and attribution before enabling): WoRMS, OBIS, GBIF, FishBase, SeaLifeBase, IUCN, Wikimedia Commons, museum open collections. Use official endpoints or authorized dumps, rate-limit, retry with backoff, save checkpoints and retain source version/retrieval date. Do not scrape paywalled or prohibited content.
Schema:
- taxon (id, accepted_name, rank, parent_id, status, external_ids)
- taxon_name (taxon_id, name, language, type)
- assertion (taxon_id, predicate, value, unit, source_id, uncertainty)
- source (provider, record_id, url, retrieved_at, license, attribution)
- occurrence (taxon_id, location, coordinate_uncertainty, date, source_id)
- media (taxon_id, sha256, uri, license, attribution, viewpoint, specimen_id)
- asset (taxon_id, input_ids, provenance, model_version, status, uri, metrics)
- job (id, taxon_id, cache_key, status, stage, attempts, lease, error_code)
Preserve source disagreements. Handle taxonomic synonyms and accepted names; avoid merging by common name alone. Restrict redistribution and sensitive occurrence coordinates as required.

## API proposal
GET /v1/species?q=&habitat=&cursor=
GET /v1/species/{id}
GET /v1/species/{id}/occurrences
GET /v1/species/{id}/assets
POST /v1/species/{id}/reconstructions (idempotency key; vetted media IDs)
GET /v1/jobs/{id}
GET /v1/jobs/{id}/events (SSE)
DELETE /v1/jobs/{id} (cancel where allowed)
GET /healthz; GET /readyz
Return structured errors, pagination and explicit units. Authenticate paid/expensive generation and admin actions, quota and limit requests.

## Operational safeguards
Allowlisted source domains, no arbitrary remote URL fetching, redirect checks, private IP blocking, byte/time limits, image decoding limits, verified file type and dimensions, hash validation, sandboxed mesh conversion, safe resource paths, retention and cleanup. Treat uploaded and retrieved content as untrusted. Track worker failures, GPU time, peak VRAM, cache hits, queue delay, p50/p95 completion, and output validation failures. Include migrations, backup/restore, CI and reproducible fixtures.

## As built (December 2026)

The sections above are the original proposal. This section records what exists and where it differs.

**Versions verified together:** Go 1.27.5, pgx 5.14, PostgreSQL 16 with PostGIS 3.5, Python 3.12, PyTorch 2.16 (CUDA 13.2), Transformers 4.57, Node 26, Next.js 16.5, React 19.3, three.js 0.188. Lock files hold the exact set.

**Sources in use:** WoRMS (CC BY 4.0), OBIS (per dataset; only CC0 and CC BY are kept), Wikimedia Commons (per file; only CC0, public domain, CC BY and CC BY-SA), English Wikipedia (CC BY-SA 4.0), Wikidata (CC0). IUCN, FishBase, SeaLifeBase, GBIF and iNaturalist are not used. Red List categories come from WoRMS records.

**Photo screening.** `make screen` segments every photo and records whether the animal is cropped, in several pieces or hard to find. Verdicts made by eye in `data/photo-review.json` take priority. They only order and explain photos; any vetted photo can still be used. Downloads are paced and stop when Wikimedia asks.

**Importer.** Each response is cached under `data/raw/cache`; that cache is the checkpoint, and deleting it forces a refresh. Freshwater species that WoRMS leaves out come from the GBIF Backbone Taxonomy and have IDs starting `gbif:`; any whose accepted name or synonym is already held from WoRMS are skipped. Marine taxon IDs are WoRMS AphiaIDs, so synonyms resolve to one record and nothing is merged by common name. Occurrence coordinates are rounded to 0.1° for every species. That is simpler and safer than keeping a list of sensitive ones.

**Image inputs.** Wikimedia refuses original files to unidentified automated clients (HTTP 429) and serves standard thumbnails. The worker therefore uses the 960 px rendition; TripoSR's input is 512 px. The rendition's SHA-256 is recorded on first use and must match afterwards.

**Cache key.** SHA-256 of taxon ID, the original file's SHA-1, its licence, the model version and the pipeline version. Preprocessing and mesh settings are covered by the pipeline version, so bump `PIPELINE_VERSION` when they change.

**Jobs.** One PostgreSQL table, claimed with `SKIP LOCKED` under a lease that a heartbeat renews. Stages are written when they begin. A worker that loses its lease cannot write a result. Jobs for an older model version fail as `version_superseded` instead of running on the wrong model.

**Browser access.** The browser talks only to the web server. Its `/atlas/*` route allows the few reads the pages need, checks the origin on writes and adds the API token on the server.

**Changes from the proposal**
- Commons files are linked from Wikimedia, not copied. Only generated models are stored.
- Assets are files under `ASSET_ROOT`. There is no S3 adapter yet.
- The API runs natively, not in Docker Compose. Compose runs only the database.
- There are no coarse previews, because TripoSR doesn't produce any. The page shows the photo and the real stage.
- `job` responses follow the contract exactly, so queue length and timings are on `/v1/queue`.
- GPU time, peak VRAM and stage timings are stored with each asset. There is no metrics exporter yet.
