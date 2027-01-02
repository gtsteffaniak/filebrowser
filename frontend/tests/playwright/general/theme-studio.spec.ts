import type { FrameLocator } from "@playwright/test";
import { expect, test } from "../test-setup.ts";

/** DOM click inside the preview iframe (avoids Firefox hit-testing on overlapping breadcrumb paint). */
function clickPreviewControl(preview: FrameLocator, selector: string) {
  return preview.locator(selector).evaluate((el) => (el as HTMLElement).click());
}

function setPreviewRangeValue(preview: FrameLocator, selector: string, value: string) {
  return preview.locator(selector).evaluate((el, v) => {
    const input = el as HTMLInputElement;
    input.value = v;
    input.dispatchEvent(new Event("input", { bubbles: true }));
  }, value);
}

test("Theme options and floating controls keep the unsaved CSS across layouts", async ({ page, checkForErrors }) => {
  test.slow();
  await page.setViewportSize({ width: 1280, height: 840 });
  await page.goto("/tools/themeStudio");
  const studio = page.locator(".theme-studio");
  await expect(studio.getByText("Select a theme or create one to begin editing.")).toBeVisible();
  const table = studio.getByRole("table", { name: "Theme" });
  await table.getByRole("row", { name: /Reduce rounded corners/ }).click();
  const divider = studio.getByRole("separator", { name: "Split view" });
  await expect(divider).toHaveAttribute("aria-valuenow", "50");
  await divider.press("ArrowLeft");
  await expect(divider).toHaveAttribute("aria-valuenow", "48");

  const options = page.locator('[aria-label="ThemeOptions-prompt"]');
  const changeTheme = studio.getByRole("button", { name: "Change theme" });
  const child = page.locator('[aria-label="ThemeActionPrompt-prompt"]');
  const editPrompt = page.locator('[aria-label="ThemeEditPrompt-prompt"]');
  await expect(studio.locator(".fab-button")).toHaveCount(1);
  const view = studio.locator(".fab-button--top-right");
  await view.click();
  await expect(divider).toBeHidden();
  await expect(studio.locator("iframe")).toBeHidden();
  await view.click();
  await expect(divider).toHaveAttribute("aria-valuenow", "48");
  await expect(studio.locator("iframe")).toBeVisible();
  await studio.getByRole("tab", { name: "CSS" }).click();
  await expect(studio.locator(".css-editor")).toBeVisible();
  const toolbar = studio.locator(".editor-toolbar");
  await expect(toolbar.getByRole("button")).toHaveCount(6);
  const save = toolbar.getByRole("button", { name: "Save" });
  const addComponent = toolbar.getByRole("button", { name: "Add component" });
  const picker = page.locator('[aria-label="ThemeComponentPicker-prompt"]');
  await expect(save).toBeDisabled();
  await expect(addComponent.locator("i")).toHaveText("add");
  await changeTheme.click();
  const apply = options.getByRole("button", { name: "Apply", exact: true });
  await expect(options.locator(".card-actions button")).toHaveCount(1);
  const optionsTable = options.getByRole("table", { name: "Theme" });
  await expect(optionsTable.getByRole("columnheader")).toHaveText(["Name", "Type", "Size", "Last modified", "Actions"]);
  await expect(optionsTable.getByText("Default", { exact: true })).toHaveCount(0);
  const rounded = optionsTable.getByRole("row", { name: /Reduce rounded corners/ });
  await expect(rounded.getByRole("cell").nth(1)).toHaveText("System");
  await expect(rounded.getByRole("cell").nth(2)).toHaveText(/bytes/);
  await expect(rounded.getByRole("cell").nth(3)).toHaveText(/\d{4}/);
  await expect(rounded.getByRole("button", { name: /Delete/ })).toHaveCount(0);
  const editRounded = rounded.getByRole("button", { name: "Edit Reduce rounded corners" });
  const preview = studio.frameLocator("iframe");
  await expect(preview.locator(".listing-item")).toHaveCount(4);
  const original = await studio.locator(".ace_content").innerText();
  await editRounded.click();
  await editPrompt.getByRole("button", { name: "Create a copy" }).click();
  await expect(child.getByText(/Create a private copy/)).toBeVisible();
  await expect(child.getByRole("textbox")).toHaveValue(/Reduce rounded corners/);
  await expect(options.locator(".prompt-close")).toBeDisabled();
  await child.locator(".prompt-close").click();
  await editPrompt.locator(".prompt-close").click();
  await options.locator(".prompt-close").click();
  await expect(studio.locator(".ace_content")).toHaveText(original, { useInnerText: true });
  await changeTheme.click();
  await rounded.click();
  await expect(options.getByRole("textbox")).toHaveCount(0);

  // Keep the test account's theme quota unchanged.
  let creates = 0;
  const ocean = { id: "test-ocean", name: "Ocean", scope: "private", revision: 1, readOnly: false, rawBytes: 160, updatedAt: 1767225600 };
  await page.route("**/api/themes", async route => {
    if (route.request().method() !== "POST") {
      const response = await route.fetch();
      const catalog = await response.json();
      return route.fulfill({ response, json: {
        ...catalog, mine: [ocean], quota: { used: 1, limit: 1, canCreate: false },
      } });
    }
    creates++;
    return route.fulfill({ status: 201, json: {
      ...ocean, ...route.request().postDataJSON(),
    } });
  });
  const add = options.getByRole("button", { name: "New", exact: true });
  await add.click();
  await expect(child.getByRole("textbox")).toHaveValue("");
  await child.getByRole("textbox", { name: "Name" }).fill("Ocean");
  expect(creates).toBe(0);
  await child.getByRole("button", { name: "Apply" }).click();
  await expect(options).toBeHidden();
  expect(creates).toBe(1);
  await expect(studio.locator(".ace_content")).toContainText("#00796b");
  await changeTheme.click();
  await expect(add).toHaveCount(0);
  const oceanRow = optionsTable.getByRole("row", { name: /Ocean/ });
  await expect(oceanRow.getByRole("cell").nth(1)).toHaveText("User");
  await oceanRow.getByRole("button", { name: "Edit Ocean" }).click();
  await expect(editPrompt.getByRole("button", { name: "Create a copy" })).toBeDisabled();
  await editPrompt.locator(".prompt-close").click();
  await oceanRow.getByRole("button", { name: "Edit Ocean" }).click();
  await editPrompt.getByRole("button", { name: "Delete" }).click();
  await expect(child.getByText("Delete “Ocean”?")).toBeVisible();
  await child.locator(".prompt-close").click();
  await editPrompt.locator(".prompt-close").click();
  await expect(oceanRow).toBeVisible();
  await rounded.click();
  await options.locator(".prompt-close").click();
  await expect(studio.locator(".ace_content")).toContainText("#00796b");
  await addComponent.click();
  const filter = picker.getByRole("searchbox");
  await picker.getByRole("button", { name: "IDs", exact: true }).click();
  await expect(picker.getByRole("button", { name: "#main" })).toBeVisible();
  await expect(picker.getByRole("button", { name: ".button" })).toHaveCount(0);
  await picker.getByRole("button", { name: "Classes", exact: true }).click();
  await filter.fill("sizeinputwrapper");
  await expect(picker.getByRole("button", { name: ".sizeInputWrapper" })).toHaveAttribute("aria-pressed", "true");
  await picker.getByRole("button", { name: "Add", exact: true }).click();
  await expect(picker).toBeHidden();
  await expect(studio.locator(".ace_content")).toContainText(".sizeInputWrapper {");
  await toolbar.getByRole("button", { name: "Undo" }).click();
  await expect(studio.locator(".ace_content")).not.toContainText(".sizeInputWrapper");
  await expect(save).toBeDisabled();
  await toolbar.getByRole("button", { name: "Redo" }).click();
  await expect(studio.locator(".ace_content")).toContainText(".sizeInputWrapper {");
  await page.route(url => url.href.includes("/api/themes") && url.href.includes("id=test-ocean"), async route => {
    const body = route.request().postDataJSON();
    await route.fulfill({ json: { ...ocean, source: body.source, revision: 2 } });
  });
  const saved = page.waitForRequest(req => req.method() === "PATCH" && req.url().includes("id=test-ocean"));
  await save.click();
  expect((await saved).postDataJSON().source).toContain(".sizeInputWrapper {\n}");
  await expect(save).toBeDisabled();
  await expect(toolbar.getByRole("button", { name: "Undo" })).toBeEnabled();
  await studio.locator(".ace_content").click();
  await expect(studio.locator(".ace_text-input")).toBeFocused();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.press("Backspace");
  const cardCss = ".card { background-color: #deab12; }";
  await page.keyboard.insertText(cardCss);
  await expect(studio.locator(".ace_content")).toHaveText(cardCss, { useInnerText: true });
  const card = preview.locator("#sidebar .headline-card");
  await expect(card).toHaveCSS("background-color", "rgb(222, 171, 18)");
  const toggle = studio.getByRole("button", { name: "Apply theme" });
  await toggle.click();
  await expect(card).not.toHaveCSS("background-color", "rgb(222, 171, 18)");
  await toggle.click();
  await expect(card).toHaveCSS("background-color", "rgb(222, 171, 18)");
  await page.setViewportSize({ width: 390, height: 800 });
  await expect(divider).toBeHidden();
  await expect(studio.locator(".ace_content")).toContainText("#deab12");
  await studio.getByRole("button", { name: "Preview", exact: true }).click();
  await expect(card).toHaveCSS("background-color", "rgb(222, 171, 18)");
  await page.setViewportSize({ width: 1280, height: 840 });
  await expect(divider).toHaveAttribute("aria-valuenow", "48");
  await changeTheme.click();
  await rounded.click();
  await expect(studio.locator(".ace_content")).toContainText("#deab12");
  page.once("dialog", dialog => dialog.accept());
  await apply.click();
  await expect(options).toBeHidden();
  await expect(card).toHaveCSS("border-radius", "4px");
  checkForErrors();
});

test("Preview controls filter samples and switch color and viewport modes", async ({ page, checkForErrors }) => {
  test.slow();
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/tools/themeStudio");
  const studio = page.locator(".theme-studio");
  await studio.getByRole("row", { name: /Reduce rounded corners/ }).click();
  const frame = studio.locator("iframe");
  const preview = studio.frameLocator("iframe");
  await expect(frame).toHaveAttribute("sandbox", "allow-same-origin");
  await studio.getByRole("button", { name: "Preview", exact: true }).click();
  await page.getByRole("option", { name: "Files and Folders", exact: true }).click();
  const listing = preview.locator('[data-sample="files"] .listing-items');
  await expect(listing).toHaveClass(/\bnormal\b/);
  await clickPreviewControl(preview, "#preview-switch-view");
  await expect(listing).toHaveClass(/\bgallery\b/);
  await setPreviewRangeValue(preview, "#preview-gallery-size", "3");
  await expect(listing).toHaveClass(/\bicons\b/);
  await clickPreviewControl(preview, "#preview-switch-view");
  await expect(listing).toHaveClass(/\bcompact\b/);
  const choose = async (name: string) => {
    await studio.getByRole("button", { name: "Preview", exact: true }).click();
    await page.getByRole("option", { name, exact: true }).click();
    await expect(studio.getByRole("button", { name: "Preview", exact: true })).toHaveAttribute("aria-expanded", "false");
  };
  await choose("Sidebar");
  await expect(preview.locator("#sidebar .quick-toggles")).toBeVisible();
  await expect(preview.locator(".listing-items")).toBeHidden();
  const source = preview.locator("#sidebar .source-button .usage-info");
  await expect(source.locator(".vue-simple-progress-bar")).toBeVisible();
  await expect(source).toContainText("42.0 GB / 100.0 GB (42%)");
  await choose("Context menu");
  await expect(preview.locator("#context-menu .selected-count-header")).toHaveText("2");
  await expect(preview.locator("#context-menu > button")).toHaveText(["Information", "Download", "Share", "Copy", "Delete"].map(label => new RegExp(`${label}$`)));
  await expect(source).toBeHidden();
  const mode = studio.getByRole("button", { name: "Dark mode" });
  const wasDark = await mode.getAttribute("aria-pressed") === "true";
  await mode.click();
  await expect(preview.locator("html")).toHaveCSS("color-scheme", wasDark ? "light" : "dark");
  const initialWidth = await frame.evaluate(el => el.clientWidth);
  await studio.getByRole("button", { name: "Mobile view" }).click();
  await expect.poll(() => frame.evaluate(el => el.clientWidth)).toBeLessThan(initialWidth);
  await choose("Prompts");
  await expect(preview.locator(".dialog:visible")).toHaveCount(3);
  await choose("Settings");
  await expect(preview.locator(".settings-items .switch").first()).toBeVisible();
  await choose("Buttons and inputs");
  const controls = preview.locator('[data-sample="controls"]');
  await expect(controls.locator(".entity-picker-row--picked .entity-picker-check")).toHaveText("check_box");
  await expect(controls.locator('input[type="checkbox"]:not(.switch input)')).toHaveCount(0);
  await expect(controls.locator(".flat-right + .flat-left").first()).toBeVisible();
  await expect(controls.locator(".expand-dropdown.flat-left.form-dropdown .expand-dropdown-trigger")).toBeVisible();
  await choose("Transfers and notices");
  await expect(preview.locator('[data-sample="activity"] .vue-simple-progress-bar')).toBeVisible();
  await choose("All");
  await expect(preview.locator("[data-sample]:visible")).toHaveCount(8);
  checkForErrors();
});

test("Basic mode inputs are disabled for read-only themes", async ({ page, checkForErrors }) => {
  await page.setViewportSize({ width: 1280, height: 840 });
  await page.goto("/tools/themeStudio");
  const studio = page.locator(".theme-studio");
  await studio.getByRole("row", { name: /Reduce rounded corners/ }).click();
  await expect(studio.getByRole("slider", { name: "Corner radius" })).toBeDisabled();
  checkForErrors();
});
