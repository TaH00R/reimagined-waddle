# Claude Code kickoff

You are the lead engineer for Reimagined Waddle, an interactive aquatic biodiversity atlas and on-demand aquatic image-to-3D research project. Read CLAUDE.md and every file under docs/ and contracts/. Treat the release criteria as requirements and later phases as planned work.

Inspect the repository and available hardware. Create a concise implementation plan with acceptance tests and begin implementation, not just discussion. Start with Phase 0: evaluate actual compatible baseline options, record licenses, run inference on permitted representative reference images, profile the hardware, export validated GLB and demonstrate a real interactive viewer. If CUDA or model weights are unavailable, document the blocker and develop a testable worker adapter without claiming inference success. Do not download prohibited assets.

Next implement the catalogue and complete vertical slice: source ingestion/normalization with provenance, searchable species profiles, real queue status, secure reconstruction jobs, asset caching and responsive 3D viewer. Keep the visual experience cinematic and usable, not a generic dashboard. Include scientific limitations and accessible photo fallback.

Use incremental changes, migrations, tests and reproducible setup. Continue through milestones while prerequisites are satisfied. At the end of each milestone, update the roadmap with verified results, remaining blockers and next steps. Do not deploy to a paid provider, publish, push to a remote, or train a large model without explicit permission. Never claim generated models are anatomically verified. Never fake a completed feature, placeholder scientific record, or metric.
