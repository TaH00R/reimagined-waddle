import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: "e2e",
  timeout: 45_000,
  fullyParallel: true,
  workers: 4,
  use: { baseURL: process.env.WEB_URL ?? "http://127.0.0.1:3000", screenshot: "only-on-failure" },
  projects: [
    { name: "desktop", use: { ...devices["Desktop Chrome"], launchOptions: { args: ["--enable-unsafe-swiftshader"] } } },
    { name: "mobile", use: { ...devices["Pixel 7"], launchOptions: { args: ["--enable-unsafe-swiftshader"] } }, grepInvert: /@desktop/ },
  ],
});
