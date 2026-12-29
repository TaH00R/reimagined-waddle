// Runs against a real stack: API, database with an imported catalogue, web app.
// Job tests replace only the job endpoints, so they need no GPU.
import AxeBuilder from "@axe-core/playwright";
import { expect, type Page, test } from "@playwright/test";

const SHARK = "/species/worms:105838"; // Carcharodon carcharias

async function withModel(page: Page) {
  await page.goto("/species?has_model=true");
  const first = page.locator(".results a").first();
  test.skip((await first.count()) === 0, "no reconstructed models in this database");
  return (await first.getAttribute("href"))!;
}

test("search finds a species by common name, synonym and misspelling", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("searchbox").fill("great white");
  await page.getByRole("button", { name: "Search" }).click();
  await expect(page.locator(".results i").getByText("Carcharodon carcharias")).toBeVisible();
  for (const q of ["Squalus carcharias", "carcharadon carcharias"]) {
    await page.goto(`/species?q=${encodeURIComponent(q)}`);
    await expect(page.locator(".results i").getByText("Carcharodon carcharias")).toBeVisible();
  }
});

test("the dive orders animals by depth and the gauge follows", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto("/");
  const depths = await page.locator(".dive [data-depth]").evaluateAll((l) => l.map((n) => Number((n as HTMLElement).dataset.depth)));
  expect(depths.length).toBeGreaterThan(20);
  expect(depths).toEqual([...depths].sort((a, b) => a - b));
  const squid = page.locator(".animal", { hasText: "Vampyroteuthis infernalis" });
  await squid.evaluate((n) => n.scrollIntoView({ block: "center" }));
  await expect(page.locator(".gauge")).toContainText("Midnight zone");
  await expect.poll(async () => Number((await page.locator(".gauge b").innerText()).replace(/\D/g, ""))).toBeGreaterThan(1000);
  await expect.poll(() => squid.locator("img").evaluate((n) => (n as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
  await squid.getByRole("link").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText(/vampire squid/i);
  expect(errors).toEqual([]);
});

test("reduced motion stops the drifting @desktop", async ({ browser, baseURL }) => {
  const page = await (await browser.newContext({ reducedMotion: "reduce", baseURL })).newPage();
  await page.goto("/");
  expect(await page.locator(".body").first().evaluate((n) => getComputedStyle(n).animationName)).toBe("none");
});

test("filters combine and survive in the address", async ({ page }) => {
  await page.goto("/species?q=shark");
  await page.getByLabel("Water", { exact: true }).selectOption("freshwater");
  await expect(page).toHaveURL(/q=shark.*habitat=freshwater/);
  await expect(page.getByLabel("Water", { exact: true })).toHaveValue("freshwater");
  await page.getByLabel("Recorded depth").selectOption({ label: "200 to 1,000 m" });
  await expect(page).toHaveURL(/min_depth=200&max_depth=1000/);
});

test("empty and invalid searches explain themselves", async ({ page }) => {
  await page.goto("/species?q=zzzzqqq");
  await expect(page.getByText("No species match.")).toBeVisible();
  await page.goto("/species?min_depth=abc");
  await expect(page.getByText("That search isn’t valid.")).toBeVisible();
  expect((await page.goto("/species/worms:999999999"))!.status()).toBe(404);
});

test("profile shows sourced facts and photo credit", async ({ page }) => {
  await page.goto(SHARK);
  await expect(page.getByRole("heading", { level: 1 })).toContainText(/white/i);
  await expect(page.locator(".facts").first()).toContainText("594 cm");
  await expect(page.locator(".facts").first()).toContainText("Vulnerable, assessed 2018");
  await expect(page.locator(".credit, .stage-bar").first()).toContainText(/CC BY|CC0|Public domain/);
  await expect(page.getByRole("img", { name: /World map with \d+ documented records/ })).toBeVisible();
});

test("no page scrolls sideways", async ({ page }) => {
  for (const path of ["/", "/species", SHARK, "/about"]) {
    await page.goto(path);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth), path).toBeLessThanOrEqual(0);
  }
});

test("pages have no detectable accessibility violations", async ({ page }) => {
  for (const path of ["/", "/species", SHARK, "/about"]) {
    await page.goto(path);
    const { violations } = await new AxeBuilder({ page }).analyze();
    expect(violations.map((v) => `${path} ${v.id}: ${v.nodes[0]?.html}`)).toEqual([]);
  }
});

test("a saved model loads, turns by keyboard, and is labelled as AI", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(await withModel(page));
  await expect(page.locator('.viewer[data-state="ready"]')).toBeVisible({ timeout: 30_000 });
  await expect(page.locator(".kind")).toHaveText("AI reconstruction");
  const canvas = page.locator(".viewer-canvas");
  const frame = async () => (await canvas.screenshot()).toString("base64");
  const before = await frame();
  await canvas.focus();
  for (let i = 0; i < 4; i++) await page.keyboard.press("ArrowRight");
  await expect.poll(frame).not.toBe(before);
  const turned = await frame();
  await page.getByRole("button", { name: "Colour" }).click();
  await expect.poll(frame).not.toBe(turned);
  await page.getByRole("button", { name: "Wireframe" }).click();
  await page.getByRole("button", { name: "Photo", exact: true }).click();
  await expect(page.getByRole("img", { name: /^Photograph of/ })).toBeVisible();
  const { violations } = await new AxeBuilder({ page }).analyze();
  expect(violations.map((v) => v.id)).toEqual([]);
  expect(errors).toEqual([]);
});

test("without WebGL the photo is offered instead @desktop", async ({ page }) => {
  await page.addInitScript(() => { HTMLCanvasElement.prototype.getContext = () => null; });
  await page.goto(await withModel(page));
  await page.getByRole("button", { name: "Show the photo" }).click();
  await expect(page.getByRole("img", { name: /^Photograph of/ })).toBeVisible();
});

async function fakeJob(page: Page, events: object[]) {
  const job = { id: "job_x", taxon_id: "worms:105838", status: "queued", stage: "queued" };
  await page.route("**/atlas/species/*/reconstructions", (r) => r.fulfill({ status: 202, json: job }));
  await page.route("**/atlas/queue", (r) => r.fulfill({ json: { queued: 1, running: 0, workers_online: 0, finished: { count: 0, p50_seconds: null } } }));
  await page.route("**/atlas/jobs/job_x/events", (r) => r.fulfill({
    contentType: "text/event-stream", body: events.map((e) => `event: job\ndata: ${JSON.stringify({ ...job, ...e })}\n\n`).join(""),
  }));
}

async function openPhoto(page: Page) {
  await page.goto(SHARK);
  await page.getByRole("button", { name: "Photo", exact: true }).click();
}

test("a failed job says why and can be retried @desktop", async ({ page }) => {
  await fakeJob(page, [{ status: "running", stage: "segmenting" }, { status: "failed", stage: "failed", error_code: "subject_not_found" }]);
  await openPhoto(page);
  await page.getByRole("button", { name: /Build a 3D model/ }).click();
  await expect(page.locator(".problem")).toContainText("No clear animal was found");
  await expect(page.getByRole("button", { name: /Build a 3D model/ })).toBeEnabled();
});

test("a waiting job shows its real stage and that no worker is online @desktop", async ({ page }) => {
  await fakeJob(page, [{}]);
  await openPhoto(page);
  await page.getByRole("button", { name: /Build a 3D model/ }).click();
  await expect(page.locator('[aria-current="step"]')).toHaveText("Waiting for a worker");
  await expect(page.getByText("No worker is online.")).toBeVisible();
});

test("the proxy refuses other origins and other routes @desktop", async ({ request }) => {
  const url = "/atlas/species/worms:105838/reconstructions";
  const body = { data: { media_ids: [1] } };
  expect((await request.post(url, body)).status()).toBe(403);
  expect((await request.post(url, { ...body, headers: { origin: "https://evil.example" } })).status()).toBe(403);
  expect((await request.get("/atlas/species")).status()).toBe(404);
  expect((await request.get("/atlas/jobs/..%2f..%2fhealthz")).status()).toBe(404);
});
