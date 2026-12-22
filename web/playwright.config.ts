import { defineConfig, devices } from "@playwright/test";

/** Runs against an app that is already up, for example `docker compose up`, with the demo people in the database. */
export default defineConfig({
  testDir: "e2e", fullyParallel: true, workers: 3, forbidOnly: !!process.env.CI, timeout: 45_000, expect: { timeout: 10_000 }, reporter: "list",
  use: {
    actionTimeout: 10_000,
    baseURL: process.env.BASE_URL ?? "http://localhost:3000", locale: "th-TH", timezoneId: "Asia/Bangkok", trace: "retain-on-failure",
    launchOptions: { executablePath: process.env.CHROMIUM_PATH || undefined },
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
