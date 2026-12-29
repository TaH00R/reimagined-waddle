/** True in the read-only copy made by scripts/export.mjs, which has no API behind it. */
export const STATIC = process.env.NEXT_PUBLIC_STATIC === "1";
/** Set when the site lives below the root of its host, as on GitHub Pages. */
export const BASE = process.env.NEXT_PUBLIC_BASE_PATH ?? "";
export const REPO = process.env.NEXT_PUBLIC_REPO_URL ?? "";

// Colons are awkward in file names, so exported pages use a hyphen.
export const speciesHref = (id: string) => `/species/${STATIC ? id.replace(":", "-") : id}`;
export const speciesId = (slug: string) => decodeURIComponent(slug).replace(/^([a-z]+)-/, "$1:");
export const atlasUrl = (path: string) => `${BASE}/atlas/${path}`;
