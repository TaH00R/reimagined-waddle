// Captures the README's screenshots and recordings from the running site.
// Usage: node scripts/demo.mjs [stills|dive|build]...   DEMO_SPECIES=<id without a model> for build.
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { chromium } from "@playwright/test";

const base = process.env.WEB_URL ?? "http://127.0.0.1:3000";
const out = resolve(import.meta.dirname, "../../../docs/media");
const parts = process.argv.slice(2);
const want = (p) => !parts.length || parts.includes(p);
mkdirSync(out, { recursive: true });
const tmp = mkdtempSync(join(tmpdir(), "waddle-demo-"));
const ffmpeg = (...args) => execFileSync("ffmpeg", ["-y", "-loglevel", "error", ...args]);
const palette = (width, fps, colours) =>
  `fps=${fps},scale=${width}:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=${colours}:stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=4:diff_mode=rectangle`;
const browser = await chromium.launch({ args: ["--enable-unsafe-swiftshader"] });

async function to(page, name, block = "center") {
  await page.locator(".animal", { hasText: name }).evaluate((n, b) => n.scrollIntoView({ block: b, behavior: "instant" }), block);
  await loaded(page);
}
async function loaded(page) {
  await page.waitForFunction(() => [...document.images].every((i) => {
    const r = i.getBoundingClientRect();
    return r.bottom < 0 || r.top > innerHeight || (i.complete && i.naturalWidth > 0);
  }), null, { timeout: 20_000 });
  await page.waitForTimeout(500);
}
const shot = (page, name) => page.screenshot({ path: join(out, `${name}.jpg`), type: "jpeg", quality: 82 });

async function stills() {
  const page = await browser.newPage({ viewport: { width: 1360, height: 850 } });
  await page.goto(base);
  await loaded(page);
  await shot(page, "home");
  await to(page, "Taeniura lymma");
  await shot(page, "sunlight");
  await to(page, "Somniosus microcephalus");
  await shot(page, "twilight");
  await to(page, "Vampyroteuthis infernalis");
  await shot(page, "midnight");
  await page.goto(`${base}/species?habitat=freshwater`);
  await loaded(page);
  await shot(page, "freshwater");
  await page.goto(`${base}/species/worms:105801`);
  await page.locator('.viewer[data-state="ready"]').waitFor({ timeout: 30_000 });
  await loaded(page);
  await shot(page, "species");
  await page.close();

  const phone = await browser.newPage({ viewport: { width: 390, height: 780 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true });
  await phone.goto(base);
  await to(phone, "Chelonia mydas");
  await shot(phone, "mobile");
  await phone.close();
}

// Drawn frame by frame, so the scroll is smooth however slow the machine is.
async function dive() {
  const page = await browser.newPage({ viewport: { width: 1120, height: 640 } });
  await page.goto(base);
  await page.evaluate(async () => {
    for (const i of document.images) i.loading = "eager";
    await Promise.all([...document.images].map((i) => i.decode().catch(() => {})));
  });
  const end = await page.locator(".animal").last().evaluate((n) => n.getBoundingClientRect().top + scrollY - 200);
  const frames = 130;
  for (let i = 0; i < frames; i++) {
    const t = i / (frames - 1);
    await page.evaluate((y) => scrollTo({ top: y, behavior: "instant" }), end * t * t * (3 - 2 * t));
    await page.screenshot({ path: join(tmp, `${String(i).padStart(4, "0")}.png`) });
  }
  await page.close();
  ffmpeg("-framerate", "10", "-i", join(tmp, "%04d.png"), "-vf", palette(720, 10, 128), join(out, "dive.gif"));
}

// One real job, at its real speed.
async function build() {
  const id = process.env.DEMO_SPECIES;
  if (!id) throw new Error("DEMO_SPECIES must name a species that has no model yet");
  const size = { width: 1120, height: 820 };
  const ctx = await browser.newContext({ viewport: size, recordVideo: { dir: tmp, size } });
  const page = await ctx.newPage();
  const t0 = Date.now();
  await page.goto(`${base}/species/${encodeURIComponent(id)}`);
  await loaded(page);
  const button = page.getByRole("button", { name: /Build a 3D model/ });
  const frame = () => page.locator(".stage").evaluate((n) => n.scrollIntoView({ block: "start", behavior: "instant" }));
  await frame();
  await page.waitForTimeout(400);
  const start = (Date.now() - t0) / 1000;
  await page.waitForTimeout(1200);
  await button.click();
  await page.locator('.viewer[data-state="ready"]').waitFor({ timeout: 60_000 });
  await frame();
  const turn = page.getByRole("button", { name: "Turn right" });
  for (let i = 0; i < 10; i++) { await turn.click(); await page.waitForTimeout(350); }
  await ctx.close();
  ffmpeg("-ss", String(start), "-i", await page.video().path(), "-vf", palette(720, 8, 128), join(out, "build.gif"));
}

// The pictures contain other people's photos, so their credits go with them.
async function credits() {
  const get = async (path) => (await fetch(`${process.env.API_URL ?? "http://127.0.0.1:8080"}${path}`)).json();
  const { animals } = await get("/v1/ocean");
  const line = (a) => `- ${a.common_name ?? a.accepted_name} (*${a.accepted_name}*): [${a.attribution.replace(/[[\]\n]/g, " ")}](<${a.page_url}>), ${a.license}`;
  const list = animals.map(line);
  const fresh = (await get("/v1/species?habitat=freshwater&limit=24")).items.filter((s) => s.photo).map((s) => line({ ...s, ...s.photo }));
  writeFileSync(join(out, "CREDITS.md"), `# Picture credits

These screenshots and recordings show photos from Wikimedia Commons, with backgrounds removed and colours tinted.
They are not covered by the project's MIT licence; each photo keeps its own. Those under a ShareAlike licence keep it here.

## The dive

${list.join("\n")}

## Freshwater list

${fresh.join("\n")}

## Species page and model recording

The photo behind each model is credited in the picture itself.
`);
}

try {
  if (want("stills")) await stills();
  if (want("dive")) await dive();
  if (want("build")) await build();
  await credits();
} finally {
  await browser.close();
  rmSync(tmp, { recursive: true, force: true });
}
