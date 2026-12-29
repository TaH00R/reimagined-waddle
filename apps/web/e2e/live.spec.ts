// The whole path with a real worker. Run with LIVE_SPECIES=worms:<id>.
import { expect, test } from "@playwright/test";

const id = process.env.LIVE_SPECIES;
test.skip(!id, "LIVE_SPECIES is not set");

test("one button makes a model, and a second visit reuses it @desktop", async ({ page }) => {
  test.setTimeout(90_000);
  const jobs: string[] = [];
  page.on("response", async (r) => { if (r.url().endsWith("/reconstructions")) jobs.push(`${r.status()} ${(await r.json()).id}`); });
  const stages = new Set<string>();
  await page.goto(`/species/${id}`);
  const build = page.getByRole("button", { name: /Build a 3D model/ });
  await build.click();
  const ready = page.locator('.viewer[data-state="ready"]');
  while (!(await ready.isVisible())) {
    const now = page.locator('[aria-current="step"]');
    if (await now.count()) stages.add(await now.first().innerText().catch(() => ""));
    await page.waitForTimeout(150);
  }
  console.log([...stages]);
  expect(stages.has("Building the shape")).toBe(true);
  await page.reload();
  await expect(ready).toBeVisible({ timeout: 20_000 });
  await page.getByRole("button", { name: "Photo", exact: true }).click();
  await build.click();
  await expect(ready).toBeVisible({ timeout: 5_000 });
  expect(jobs[0]).toMatch(/^202 /);
  expect(jobs[1]).toBe(jobs[0]!.replace("202", "200"));
  await page.locator(".stage").screenshot({ path: "test-results/live.png" });
});
