import { defineConfig, devices } from "@playwright/test";

/**
 * User acceptance tests: real browsers acting as real visitors.
 *
 * BASE_URL   target (default http://localhost:8080 — the UAT workflow starts the
 *            app in Docker with fixtures + the devauth fake sign-in provider)
 * UAT_REMOTE "1" when targeting deployed staging: skips specs tagged @local
 *            (they need devauth, which never ships to staging/prod).
 */
const baseURL = process.env.BASE_URL ?? "http://localhost:8080";
const remote = process.env.UAT_REMOTE === "1";

export default defineConfig({
  testDir: "./tests",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: [["list"], ["html", { open: "never" }], ["json", { outputFile: "results.json" }]],
  grepInvert: remote ? /@local/ : undefined,
  use: {
    baseURL,
    trace: "retain-on-failure",
    screenshot: "on",
    video: "retain-on-failure",
  },
  projects: [
    { name: "desktop-chrome", use: { ...devices["Desktop Chrome"] }, testIgnore: /mobile\.spec/ },
    { name: "desktop-safari", use: { ...devices["Desktop Safari"] }, testMatch: /guest\.spec/ },
    { name: "iphone", use: { ...devices["iPhone 15"] }, testMatch: /(mobile|guest)\.spec/ },
    { name: "android", use: { ...devices["Pixel 7"] }, testMatch: /mobile\.spec/ },
  ],
});
