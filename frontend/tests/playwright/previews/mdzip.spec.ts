import { devices } from "@playwright/test";
import { expect, test } from "../test-setup.ts";

for (const viewport of ["desktop", "phone"] as const) {
  test.describe(`MDZip ${viewport}`, () => {
    if (viewport === "phone") {
      const phone = devices["iPhone 13"];
      test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, deviceScaleFactor: phone.deviceScaleFactor, userAgent: phone.userAgent });
    }

    for (const mode of ["project", "document"]) {
      test(`${mode} archive links, assets and sanitized HTML`, async ({ page }) => {
        let downloads = 0;
        page.on("download", () => { downloads++; });
        await page.goto(`/files/playwright-files/mdzip/${mode}.mdz`);
        const viewer = page.locator(".mdzip-container");
        await expect(viewer.getByRole("heading", { name: "MDZip Preview Demo", exact: true })).toBeVisible();
        await expect.poll(() => viewer.locator('img[alt="Example image"]').evaluate((image) => (image as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
        expect(await page.evaluate(() => (window as Window & { mdzipExecuted?: boolean }).mdzipExecuted)).toBeUndefined();
        await expect(viewer.locator("script, [onerror]")).toHaveCount(0);
        const url = page.url();
        await viewer.getByRole("link", { name: "Missing document" }).click();
        await expect(page).toHaveURL(url);
        await viewer.getByRole("link", { name: "Read the guide" }).click();
        await expect(viewer.getByRole("heading", { name: "Getting started", exact: true })).toBeVisible();
        await viewer.getByRole("link", { name: "Back to overview" }).click();
        await expect(viewer.getByRole("heading", { name: "MDZip Preview Demo", exact: true })).toBeVisible();
        expect(downloads).toBe(0);
        if (viewport === "phone") {
          const box = await viewer.boundingBox();
          expect(box?.width).toBeLessThanOrEqual(390);
        }
      });
    }

    test("invalid archive shows an error", async ({ page }) => {
      await page.goto("/files/playwright-files/mdzip/broken.mdz");
      await expect(page.locator('.mdzip-container [role="alert"]')).toBeVisible();
      await expect(page.locator('.mdzip-container [role="status"]')).toHaveCount(0);
    });
  });
}
