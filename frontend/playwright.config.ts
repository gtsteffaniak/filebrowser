import { defineConfig, devices } from "@playwright/test";
import type { PlaywrightFixtureOptions } from "./tests/playwright/test-setup.ts";

/**
 * Read environment variables from file.
 * https://github.com/motdotla/dotenv
 */
// require('dotenv').config();

/**
 * See https://playwright.dev/docs/test-configuration.
 */
export default defineConfig<PlaywrightFixtureOptions>({
  globalSetup: "./tests/playwright/global-setup",
  timeout: 5000,
  globalTimeout: 480_000,
  testDir: "./tests/playwright/settings",
  /* Run tests in files in parallel */
  fullyParallel: false,
  /* Fail the build on CI if you accidentally left test.only in the source code. */
  forbidOnly: false,
  /* Retry on CI only */
  retries: 1,
  /* Opt out of parallel tests on CI. */
  workers: 1,
  /* Reporter to use. See https://playwright.dev/docs/test-reporters */
  reporter: "line",
  /* Shared settings for all the projects below. See https://playwright.dev/docs/api/class-testoptions. */
  use: {
    actionTimeout: 5000,
    storageState: "loginAuth.json",
    /* Base URL to use in actions like `await page.goto('/')`. */
    baseURL: "http://127.0.0.1/",

    /* Collect trace when retrying the failed test. See https://playwright.dev/docs/trace-viewer */
    trace: "on-first-retry",

    /* Set default locale to English (US) */
    locale: "en-US",
  },

  /* Configure projects for major browsers */
  projects: [
    {
      name: "dark-screenshots",
      use: {
        ...devices["Desktop Chrome"],
        theme: 'dark',
      },
      /* Include every spec under testDir (prompts.spec.ts, settings-screenshots, etc.) */
      testMatch: /\.spec\.ts$/,
      retries: 0,
    },
    {
      name: "light-screenshots",
      use: {
        ...devices["Desktop Chrome"],
        theme: 'light',
      },
      testMatch: /\.spec\.ts$/,
      retries: 0,
    },
  ],
});
