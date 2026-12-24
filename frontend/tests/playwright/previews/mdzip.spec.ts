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
          const workspace = viewer.locator('[data-ref="workspace-shell"]');
          const widths = await workspace.evaluate((element) => ({
            width: element.getBoundingClientRect().width,
            content: element.scrollWidth,
            viewport: element.clientWidth,
          }));
          expect(widths.viewport).toBeGreaterThan(0);
          expect(widths.width).toBeLessThanOrEqual(390);
          expect(widths.content).toBeLessThanOrEqual(widths.viewport);
          const preview = viewer.locator('[data-ref="preview-content"]');
          expect(await preview.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true);
        }
      });
    }

    test("a corrupt image leaves document navigation usable", async ({ page }) => {
      await page.goto("/files/playwright-files/mdzip/corrupt-image.mdz");
      const viewer = page.locator(".mdzip-container");
      await expect(viewer.getByRole("heading", { name: "MDZip Preview Demo", exact: true })).toBeVisible();
      await expect(page.locator(".toast-message")).toBeVisible();
      await expect(viewer.locator('[role="alert"]')).toHaveCount(0);
      await viewer.getByRole("link", { name: "Read the guide" }).click();
      await expect(viewer.getByRole("heading", { name: "Getting started", exact: true })).toBeVisible();
    });

    test("find input arrows move the caret without changing files", async ({ page }) => {
      await page.goto("/files/playwright-files/mdzip/document.mdz");
      const viewer = page.locator(".mdzip-container");
      await expect(viewer.getByRole("heading", { name: "MDZip Preview Demo", exact: true })).toBeVisible();
      await expect(page.locator(".nav-next")).toHaveCount(1);
      await viewer.locator('[data-ref="search-btn"]').click();
      const find = viewer.locator('[data-ref="preview-find-input"]');
      await find.fill("portable");
      await find.press("Home");
      const url = page.url();
      await find.press("ArrowRight");
      await expect.poll(() => find.evaluate((input) => (input as HTMLInputElement).selectionStart)).toBe(1);
      await find.press("ArrowLeft");
      await expect.poll(() => find.evaluate((input) => (input as HTMLInputElement).selectionStart)).toBe(0);
      await expect(page).toHaveURL(url);
      await expect(find).toHaveValue("portable");
    });

    test("invalid archive shows an error", async ({ page }) => {
      await page.goto("/files/playwright-files/mdzip/broken.mdz");
      await expect(page.locator('.mdzip-container [role="alert"]')).toBeVisible();
      await expect(page.locator('.mdzip-container [role="status"]')).toHaveCount(0);
    });
  });
}
