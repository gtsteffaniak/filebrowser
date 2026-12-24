//import { Page } from "@playwright/test";
import { setTimeout as sleep } from "node:timers/promises";
import {
  ensureListingViewMode,
  ensureUserDarkMode,
  expect,
  test,
  waitForListing3dThumbnails,
} from "../test-setup.ts";

const jpgQuality = 85;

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

// run npx playwright test --ui to run these tests locally in ui mode
test("each view mode", async ({ page, theme }) => {
  test.setTimeout(30_000);
  if (theme === 'light') {
    return;
  }
  await page.goto("/files/files/playwright/");
  await ensureListingViewMode(page, "normal");
  await sleep(250);
  await page.screenshot({ path: `./generated/listing/view-mode-normal-${theme}.jpg`, quality: jpgQuality });
  await ensureListingViewMode(page, "gallery");
  await sleep(250);
  await page.screenshot({ path: `./generated/listing/view-mode-gallery-${theme}.jpg`, quality: jpgQuality });
  await ensureListingViewMode(page, "list");
  await sleep(250);
  await page.screenshot({ path: `./generated/listing/view-mode-list-${theme}.jpg`, quality: jpgQuality });
  await ensureListingViewMode(page, "normal");
});

// run npx playwright test --ui to run these tests locally in ui mode
test("context menu", async ({ page, theme }) => {
  await page.goto("/files/files/playwright/");
  await ensureListingViewMode(page, "normal");
  await page.locator('a[aria-label="file.tar.gz"]').waitFor({ state: 'visible' });
  await page.locator('a[aria-label="file.tar.gz"]').click({ button: "right" });
  await page.locator('.selected-count-header').waitFor({ state: 'visible' });
  await expect(page.locator('.selected-count-header')).toHaveText('1');
  await sleep(250);
  await page.locator('#context-menu').screenshot({ path: `./generated/context-menu/${theme}.jpg`, quality: jpgQuality });
  if (theme === 'light') {
    return;
  }
  await page.screenshot({ path: `./generated/listing/right-click-${theme}.jpg`, quality: jpgQuality });
  // assert options exist and don't exist
  await expect(page.locator('button[aria-label="New folder"]')).toBeHidden();
  await expect(page.locator('button[aria-label="New file"]')).toBeHidden();
  await expect(page.locator('button[aria-label="Upload"]')).toBeHidden();
  await expect(page.locator('button[aria-label="Info"]')).toBeVisible();
  await expect(page.locator('button[aria-label="Download"]')).toBeVisible();
  await expect(page.locator('button[aria-label="Share"]')).toBeVisible();
  await expect(page.locator('button[aria-label="Delete"]')).toBeVisible();
  await expect(page.locator('button[aria-label="Rename"]')).toBeVisible();
  await expect(page.locator('button[aria-label="Move file"]')).toBeVisible();
  await expect(page.locator('button[aria-label="Copy file"]')).toBeVisible();
  await expect(page.locator('button[aria-label="Select all"]')).toBeVisible();
  await expect(page.locator('button[aria-label="Create archive"]')).toBeHidden();
});

test("info from search", async ({ page, theme }) => {
  if (theme === 'light') {
    return;
  }
  await page.goto("/files/files/playwright/");
  await ensureListingViewMode(page, "normal");
  await page.locator('#search-bar-input').click()
  await page.locator('#search-input').fill('file.tar.gz');
  await expect(page.locator('#result-list')).toHaveCount(1);
  await sleep(500);
  await page.screenshot({ path: `./generated/search/from-listing-${theme}.jpg`, quality: jpgQuality });
  await page.locator('li[aria-label="file.tar.gz"]').click({ button: "right" });
  await expect(page.locator('button[aria-label="Info"]')).toBeVisible();
  await sleep(500);
  await page.screenshot({ path: `./generated/search/right-click-${theme}.jpg`, quality: jpgQuality });
  await page.locator('button[aria-label="Info"]').click();
  await expect(page.locator('span[aria-label="info display name"]')).toHaveText('file.tar.gz');
  await sleep(500);
  await page.screenshot({ path: `./generated/search/info-from-search-${theme}.jpg`, quality: jpgQuality });
})

test("no viewer available", async ({ page, theme }) => {
  if (theme === 'light') {
    return;
  }
  await page.goto("/files/playwright/file.tar.gz");
  await expect(page).toHaveTitle("FileBrowser Quantum - Files - file.tar.gz");
  await sleep(500);
  await page.screenshot({ path: `./generated/viewer/no-viewer-available-${theme}.jpg`, quality: jpgQuality });
})

test("html preview resolves relative media and links", async ({ page, theme }) => {
  const previewBg = "rgb(13, 26, 18)";

  await page.goto("/files/playwright/files/index.html");
  await expect(page).toHaveTitle("FileBrowser Quantum - Files - index.html");

  const preview = page.frameLocator('iframe.html-content');
  const image = preview.locator('img').first();
  await expect(image).toBeVisible();
  // the relative image path resolved and the image decoded
  await expect.poll(() => image.evaluate((el) => (el as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
  await expect(preview.locator('video')).toHaveAttribute('src', /sample-640x480\.mp4/);
  // the sidecar stylesheet was rewritten and applied
  await expect.poll(() => preview.locator('body').evaluate((el) => getComputedStyle(el).backgroundColor)).toBe(previewBg);

  await sleep(500);
  await page.screenshot({ path: `./generated/viewer/html-preview-relative-paths-${theme}.jpg`, quality: jpgQuality });

  // relative link to another local HTML file navigates the top-level viewer
  await preview.getByRole("link", { name: "Child page" }).click();
  await expect(page).toHaveTitle("FileBrowser Quantum - Files - child.html");

  const child = page.frameLocator('iframe.html-content');
  // the child page is one directory deeper and uses ../styles.css
  await expect.poll(() => child.locator('body').evaluate((el) => getComputedStyle(el).backgroundColor)).toBe(previewBg);
  // external https resources are left untouched instead of being rewritten
  await expect(child.locator('img')).toHaveAttribute('src', /^https:\/\/filebrowserquantum\.com\//);
  const backLink = child.getByRole("link", { name: "Back" });
  await expect(backLink).toBeVisible();
  // the viewer adjusts the iframe height after load, which can move the link
  // while Playwright waits for stability; click it directly instead.
  await sleep(500);
  await backLink.click({ force: true });
  await expect(page).toHaveTitle("FileBrowser Quantum - Files - index.html");
})

test("copy from listing to new folder", async ({ page, theme }) => {
  if (theme === 'light') {
    return;
  }
  await page.goto("/files/files/playwright/");
  await page.locator('a[aria-label="copyme.txt"]').waitFor({ state: 'visible' });
  await page.locator('a[aria-label="copyme.txt"]').click({ button: "right" });
  await page.locator('.selected-count-header').waitFor({ state: 'visible' });
  await expect(page.locator('.selected-count-header')).toHaveText('1');
  await page.locator('button[aria-label="Copy file"]').click();
  await expect(page.locator('div[aria-label="copy-prompt"] .move-copy-path-picker')).toHaveText('/ (playwright)');
  await expect(page.locator('li[aria-selected="true"]')).toHaveCount(0);
  await page.locator('.card-content .listing-items div[aria-label="myfolder"]').click();
  await expect(page.locator('.card-content .listing-items div[aria-selected="true"]')).toHaveCount(1);
  await sleep(500);
  await page.screenshot({ path: `./generated/prompts/copy-to-new-folder-${theme}.jpg`, quality: jpgQuality });
})

test("breadcrumbs navigation checks", async ({ page, theme }) => {
  await page.goto("/files/files/playwright/");
  await ensureListingViewMode(page, "normal");
  await page.goto("/files/playwright/myfolder");
  await page.locator('#breadcrumbs').waitFor();
  let spanChildrenCount = await page.locator('#breadcrumbs > ul > li.item').count();
  expect(spanChildrenCount).toBe(1);
  let breadCrumbLink = page.locator('a[aria-label="breadcrumb-link-myfolder"]')
  await expect(breadCrumbLink).toHaveText("myfolder");
  await page.goto("/files/playwright/myfolder/testdata");
  await page.locator('#breadcrumbs').waitFor();
  spanChildrenCount = await page.locator('#breadcrumbs > ul > li.item').count();
  expect(spanChildrenCount).toBe(2);
  breadCrumbLink = page.locator('a[aria-label="breadcrumb-link-testdata"]')
  await expect(breadCrumbLink).toHaveText("testdata");
  await ensureListingViewMode(page, "normal");
  await sleep(500);
  await page.screenshot({ path: `./generated/listing/breadcrumbs-navigation-${theme}.jpg`, quality: jpgQuality });
})


test("delete file", async ({ page, theme }) => {
  if (theme === 'light') {
    return;
  }
  await page.goto("/files/files/playwright/");
  await page.locator('a[aria-label="deleteme.txt"]').waitFor({ state: 'visible' });
  await page.locator('a[aria-label="deleteme.txt"]').click({ button: "right" });
  await page.locator('.selected-count-header').waitFor({ state: 'visible' });
  await expect(page.locator('.selected-count-header')).toHaveText('1');
  await page.locator('button[aria-label="Delete"]').click();
  await expect(page.locator('.card-message')).toHaveText('Are you sure you want to delete this file/folder?');
  await expect(page.locator('.delete-item-wrapper > .listing-item > .text > .name')).toContainText('/deleteme.txt');
  await sleep(500);
  await page.screenshot({ path: `./generated/prompts/delete-deleteme.txt-${theme}.jpg`, quality: jpgQuality });
})

test("text file editor -- text", async ({ page, theme }) => {
  if (theme === 'light') {
    return;
  }
  await page.goto("/files/playwright/copyme.txt");
  await page.locator(".ace_content").click();
  await page.keyboard.type("\nYou can edit this file, it shows styles based on formatting.\n\n Works on all text-based files under 25MB limit.");
  await sleep(500);
  await page.screenshot({ path: `./generated/viewer/editor-copyme.txt-${theme}.jpg`, quality: jpgQuality });
});


test("text file editor -- javascript", async ({ page, theme }) => {
  await page.goto("/files/playwright/text-files/javascript.js");
  await sleep(500);
  await page.screenshot({ path: `./generated/viewer/editor-javascript.js-${theme}.jpg`, quality: jpgQuality });
});

test("text file editor -- bash", async ({ page,theme }) => {
  await page.goto("/files/playwright/text-files/bash.sh");
  await sleep(500);
  await page.screenshot({ path: `./generated/viewer/editor-bash.sh-${theme}.jpg`, quality: jpgQuality });
});

test("markdown viewer", async ({ page, theme }) => {
  if (theme === "light") {
    return;
  }
  await ensureUserDarkMode(page, true);
  await page.goto("/files/playwright/files/for testing.md");
  await expect(page).toHaveTitle("FileBrowser Quantum - Files - for testing.md");
  await expect(page.locator("#markedown-viewer")).toContainText("this is a test");
  await expect(page.locator("html")).toHaveClass(/dark-mode/);
  await sleep(500);
  await page.screenshot({ path: `./generated/viewer/markdown-viewer-${theme}.jpg`, quality: jpgQuality });
});

test("3d file preview thumbnails", async ({ page, checkForErrors, theme }) => {
  test.setTimeout(60_000);
  if (theme === 'light') {
    return;
  }
  await page.goto("/files/files/playwright/");
  await expect(page).toHaveTitle("FileBrowser Quantum - Files - playwright-files");
  await page.locator('a[aria-label="myfolder"]').waitFor({ state: 'visible' });
  await page.locator('a[aria-label="myfolder"]').dblclick();
  await expect(page).toHaveTitle("FileBrowser Quantum - Files - myfolder");
  await page.locator('a[aria-label="3dmodels"]').waitFor({ state: 'visible' });
  await page.locator('a[aria-label="3dmodels"]').dblclick();
  await expect(page).toHaveTitle("FileBrowser Quantum - Files - 3dmodels");
  await waitForListing3dThumbnails(page);
  await sleep(250);
  await page.screenshot({ path: `./generated/thumbnails/3d-model-${theme}.jpg`, quality: jpgQuality });
  checkForErrors();
});

// 3d file preview, cycle through all 3d files and confirm no errors
test("3d file preview", async ({ page, checkForErrors, theme}) => {
  if (theme === 'light') {
    return;
  }
  await page.goto("/files/files/playwright/");
  await expect(page).toHaveTitle("FileBrowser Quantum - Files - playwright-files");
  await page.locator('a[aria-label="myfolder"]').waitFor({ state: 'visible' });
  await page.locator('a[aria-label="myfolder"]').dblclick();
  await expect(page).toHaveTitle("FileBrowser Quantum - Files - myfolder");
  await page.locator('a[aria-label="3dmodels"]').waitFor({ state: 'visible' });
  await page.locator('a[aria-label="3dmodels"]').dblclick();
  await expect(page).toHaveTitle("FileBrowser Quantum - Files - 3dmodels");
  await page.locator('a[aria-label="Lowpoly_tree_sample.dae"]').waitFor({ state: 'visible' });
  await page.locator('a[aria-label="Lowpoly_tree_sample.dae"]').dblclick();
  await expect(page).toHaveTitle("FileBrowser Quantum - Files - Lowpoly_tree_sample.dae");
  // check previews work
  await page.locator('.threejs-viewer .loading-overlay').waitFor({ state: 'visible' });
  await page.locator('.threejs-viewer canvas').waitFor({ state: 'visible' })
  await sleep(500);
  await page.screenshot({ path: `./generated/viewer/3d-model-${theme}.jpg`, quality: jpgQuality });
  checkForErrors();
});
