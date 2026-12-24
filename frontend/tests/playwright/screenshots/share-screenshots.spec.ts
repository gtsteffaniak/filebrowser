// import { Page } from "@playwright/test";
import { test } from "../test-setup.ts";

//const jpgQuality = 85;

// this file has playwright tests that create screenshots of the UI
test("setup theme", async ({ page, theme }) => {
  if (theme === 'light') {
    await page.goto("/files/files/playwright/");
    // only toggle if active
    const div = page.locator('div[aria-label="Toggle Theme"]')
    if (await div.evaluate(el => el.classList.contains('active'))) {
      await div.click();
    }
  }
});
