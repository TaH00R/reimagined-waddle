// Search for the read-only export. It follows the API's listSpecies: names
// first, then higher taxa and groups, with trigram matching for misspellings.
import type { Species } from "./types";

export type Entry = Species & {
  /** Best names first: accepted, synonyms, then common names. */
  names: string[];
  taxa: string[];
  /** Depth bands with enough records, as "min-max". */
  bands: string[];
};
export type Index = { groups: { name: string; count: number }[]; species: Entry[] };

const RED_LIST: Record<string, string> = {
  "critically-endangered": "critically endangered", endangered: "endangered", vulnerable: "vulnerable",
  "near-threatened": "near threatened", "least-concern": "least concern", "data-deficient": "data deficient",
};

function trigrams(s: string) {
  const out = new Set<string>();
  for (const word of s.toLowerCase().match(/[\p{L}\p{N}]+/gu) ?? []) {
    const w = `  ${word} `;
    for (let i = 0; i < w.length - 2; i++) out.add(w.slice(i, i + 3));
  }
  return out;
}

export function similarity(a: Set<string>, b: Set<string>) {
  let both = 0;
  for (const t of a) if (b.has(t)) both++;
  return a.size + b.size ? both / (a.size + b.size - both) : 0;
}

function score(e: Entry, q: string, grams: Set<string>): { score: number; name: string | null } | null {
  let best = 0;
  let name: string | null = null;
  for (const n of e.names) {
    const l = n.toLowerCase();
    let s = l === q ? 4 : l.startsWith(q) ? 3 : l.includes(q) ? 2 : 0;
    if (!s && best < 1) {
      s = similarity(trigrams(l), grams);
      if (s <= 0.3) s = 0;
    }
    if (s > best) [best, name] = [s, n];
  }
  if (best < 1.5 && e.taxa.some((t) => t.toLowerCase().startsWith(q))) best = 1.5;
  if (best < 1.4 && e.group.toLowerCase().includes(q)) best = 1.4;
  return best ? { score: best, name } : null;
}

/** Entries must be in order of prominence, which breaks ties. */
export function search(all: Entry[], p: URLSearchParams): Species[] {
  const q = (p.get("q") ?? "").toLowerCase().split(/\s+/).filter(Boolean).join(" ");
  const habitat = p.get("habitat"), group = p.get("group"), red = RED_LIST[p.get("conservation") ?? ""];
  const band = p.get("min_depth") || p.get("max_depth") ? `${p.get("min_depth")}-${p.get("max_depth")}` : null;
  const kept = all.filter((e) =>
    (!habitat || e[habitat as "marine" | "brackish" | "freshwater"]) && (!group || e.group === group) &&
    (!red || e.iucn_category?.toLowerCase().startsWith(red)) && (p.get("has_model") !== "true" || e.has_model) &&
    (!band || e.bands.includes(band)));
  if (!q) return kept;
  const grams = trigrams(q);
  return kept.flatMap((e) => { const hit = score(e, q, grams); return hit ? [{ e, hit }] : []; })
    .sort((a, b) => b.hit.score - a.hit.score)
    .map(({ e, hit }) => ({ ...e, matched_name: hit.name }));
}
