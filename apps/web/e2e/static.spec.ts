// Checks a read-only export. Run with STATIC_URL=http://host/base/ (see `make pages-check`).
import AxeBuilder from "@axe-core/playwright";
import { expect, test } from "@playwright/test";

const root = process.env.STATIC_URL ?? "";
const api = process.env.API_URL ?? "http://127.0.0.1:8080";
test.skip(!root, "STATIC_URL is not set");

test("the export works below a subfolder, without an API", async ({ page }) => {
  const bad: string[] = [];
  page.on("pageerror", (e) => bad.push(e.message));
  page.on("console", (m) => { if (m.type() === "error" && /Content Security Policy/.test(m.text())) bad.push(m.text()); });
  page.on("response", (r) => { if (r.url().startsWith(new URL(root).origin) && r.status() >= 400) bad.push(`${r.status()} ${r.url()}`); });
  await page.goto(root);
  await expect.poll(() => page.locator(".animal img").first().evaluate((n) => (n as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
  await page.getByRole("searchbox").fill("carcharadon carcharias");
  await page.getByRole("button", { name: "Search" }).click();
  await page.locator(".results a", { hasText: "Carcharodon carcharias" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText(/great white shark/i);
  await expect(page.locator(".map image")).toHaveAttribute("href", /world\.svg$/);
  await page.goto(`${root}species/worms-105801/`);
  await expect(page.locator('.viewer[data-state="ready"]')).toBeVisible({ timeout: 30_000 });
  await page.getByRole("button", { name: "Photo", exact: true }).click();
  await expect(page.getByText("read-only copy")).toBeVisible();
  await expect(page.getByRole("button", { name: /Build a 3D model/ })).toHaveCount(0);
  await page.reload();
  await page.getByRole("link", { name: "Carcharhinidae" }).click();
  await expect(page.locator(".results")).toContainText("Prionace glauca");
  expect(bad).toEqual([]);
});

test("browser search agrees with the API @desktop", async ({ page, request }) => {
  for (const q of ["q=octopus", "q=Lamnidae", "q=Squalus+carcharias", "habitat=freshwater", "min_depth=1000&max_depth=11000",
    "group=Sharks&conservation=endangered", "has_model=true", "q=carcharadon+carcharias", "q=zzzzqqq"]) {
    const want = await (await request.get(`${api}/v1/species?${q}&limit=24`)).json();
    await page.goto(`${root}species/?${q}`);
    if (!want.total) { await expect(page.getByText("No species match")).toBeVisible(); continue; }
    await expect(page.getByRole("status"), q).toHaveText(`${want.total.toLocaleString("en")} species`);
    const got = await page.locator(".results i").allInnerTexts();
    expect(got.slice(0, 3), q).toEqual(want.items.slice(0, 3).map((s: { accepted_name: string }) => s.accepted_name));
  }
});

test("exported pages have no detectable accessibility violations @desktop", async ({ page }) => {
  for (const path of ["", "species/", "species/worms-105801/", "about/"]) {
    await page.goto(root + path);
    await page.waitForLoadState("load");
    expect((await new AxeBuilder({ page }).analyze()).violations.map((v) => v.id), path).toEqual([]);
  }
});
