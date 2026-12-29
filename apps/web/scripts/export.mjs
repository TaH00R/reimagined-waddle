// Makes a read-only copy of the site in out/, for hosts that only serve files.
// Needs the API running. Env: BASE_PATH (such as /reimagined-waddle), REPO_URL, API_URL.
import { execFileSync } from "node:child_process";
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";

const api = process.env.API_URL ?? "http://127.0.0.1:8080";
const web = resolve(import.meta.dirname, "..");
const out = join(web, "out");

async function get(path) {
  const res = await fetch(api + path);
  if (!res.ok) throw new Error(`${res.status} for ${path}`);
  return res;
}
const json = async (path) => (await get(path)).json();
async function all(filter = "") {
  const items = [];
  for (let cursor = ""; cursor !== null; ) {
    const page = await json(`/v1/species?limit=100${filter}${cursor && `&cursor=${encodeURIComponent(cursor)}`}`);
    items.push(...page.items);
    cursor = page.next_cursor;
  }
  return items;
}
async function each(list, n, fn) {
  const todo = list.entries();
  await Promise.all(Array.from({ length: n }, async () => { for (const [i, x] of todo) await fn(x, i); }));
}
async function save(from, to) {
  const file = join(out, "atlas", to);
  mkdirSync(dirname(file), { recursive: true });
  writeFileSync(file, Buffer.from(await (await get(from)).arrayBuffer()));
}

// Pages are fetched through Next's cache, which must not outlive the data.
rmSync(join(web, ".next/cache/fetch-cache"), { recursive: true, force: true });
execFileSync("npx", ["next", "build"], {
  cwd: web, stdio: "inherit",
  env: { ...process.env, NEXT_PUBLIC_STATIC: "1", NEXT_PUBLIC_BASE_PATH: process.env.BASE_PATH ?? "", NEXT_PUBLIC_REPO_URL: process.env.REPO_URL ?? "" },
});

const species = await all();
const bands = {};
for (const [min, max] of [[0, 200], [200, 1000], [1000, 11000]])
  bands[`${min}-${max}`] = new Set((await all(`&min_depth=${min}&max_depth=${max}`)).map((s) => s.id));
const entries = new Array(species.length);
const models = [];
await each(species, 8, async (s, i) => {
  const { detail } = await json(`/v1/species/${encodeURIComponent(s.id)}`);
  const rank = { accepted: 0, synonym: 1, vernacular: 2 };
  const names = detail.names.sort((a, b) => rank[a.type] - rank[b.type] || (b.language === "eng") - (a.language === "eng"));
  const { id, accepted_name, common_name, group, marine, brackish, freshwater, iucn_category, has_model, photo } = s;
  entries[i] = {
    id, accepted_name, common_name, group, marine, brackish, freshwater, iucn_category, has_model, matched_name: null,
    photo: photo && { thumb_url: photo.thumb_url },
    names: [...new Set(names.map((n) => n.name))], taxa: detail.lineage.map((t) => t.name),
    bands: Object.keys(bands).filter((b) => bands[b].has(id)),
  };
  if (has_model) models.push(...(await json(`/v1/species/${encodeURIComponent(id)}/assets`)).items);
});
const { groups } = await json("/v1/facets");
mkdirSync(join(out, "atlas"), { recursive: true });
writeFileSync(join(out, "atlas/index.json"), JSON.stringify({ groups, species: entries }));
const { animals } = await json("/v1/ocean");
await each(animals, 8, (a) => save(a.image, a.image.replace("/v1/", "")));
await each(models, 4, (m) => save(`/v1/assets/${m.id}/model.glb`, `assets/${m.id}/model.glb`));
writeFileSync(join(out, ".nojekyll"), "");
console.log(`exported ${species.length} species, ${animals.length} cutouts, ${models.length} models`);
