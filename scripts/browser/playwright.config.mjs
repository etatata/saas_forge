import { defineConfig } from "@playwright/test";
import path from "node:path";
const artifacts = process.env.BROWSER_TEST_ARTIFACT_DIR;
if (!artifacts)
  throw new Error("use pnpm test:browser to start the isolated fixture");
export default defineConfig({
  testDir: ".",
  testMatch: "mainline.spec.mjs",
  workers: 1,
  retries: 0,
  forbidOnly: true,
  timeout: 60000,
  globalTimeout: 150000,
  reporter: [
    ["list"],
    ["json", { outputFile: path.join(artifacts, "playwright.json") }],
  ],
  outputDir: path.join(artifacts, "screenshots"),
  use: {
    browserName: "chromium",
    viewport: { width: 1440, height: 1100 },
    baseURL: process.env.BROWSER_MAINLINE_ORIGIN,
    launchOptions: {
      executablePath: process.env.BROWSER_EXECUTABLE || undefined,
    },
    screenshot: "only-on-failure",
    trace: "off",
  },
});
