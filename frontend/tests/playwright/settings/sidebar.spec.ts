import { expect, test } from "../test-setup.ts";

test("check default sidebar links are added to sidebar", async ({ page, checkForErrors }) => {
    await page.goto("/files/playwright%20+%20files/");
    await expect(page).toHaveTitle("Graham's Filebrowser - Files - playwright-files");
    const sidebarAnchors = page.locator(".sidebar-links .inner-card > a");
    await expect(sidebarAnchors).toHaveCount(4);

    const pwFiles = page.getByRole("link", { name: "playwright + files", exact: true });
    await expect(pwFiles).toBeVisible();
    await expect(sidebarAnchors.first()).toHaveAttribute("aria-label", "playwright + files");

    await page.getByRole("link", { name: "docker", exact: true }).waitFor({ state: "visible" });
    await page.getByRole("link", { name: "access", exact: true }).waitFor({ state: "visible" });
    checkForErrors();
});

test("check sidebar source links are formatted correctly", async ({ page, checkForErrors }) => {
    await page.goto("/files/playwright%20+%20files/");
    await expect(page).toHaveTitle("Graham's Filebrowser - Files - playwright-files");

    const pwFiles = page.getByRole("link", { name: "playwright + files", exact: true });

    await expect(pwFiles).toBeVisible();
    await expect(pwFiles).toHaveAttribute(
        "href",
        /playwright%20%2B%20files/,
    );
    await expect(pwFiles).toHaveClass(/source-button/);
    await expect(pwFiles).toHaveClass(/sidebar-link-button/);

    // Indexing / realtime status (Links.vue): svg.realtime-pulse.ready when source is ready
    await expect(pwFiles.locator("svg.realtime-pulse.ready")).toBeVisible();

    // ProgressBar.vue renders vue-simple-progress under .usage-info
    const progress = pwFiles.locator(".usage-info .vue-simple-progress");
    await expect(progress).toBeVisible();
    // At 0% fill the inner bar has no layout box; Playwright reports it hidden (esp. Firefox).
    await expect(progress.locator(".vue-simple-progress-bar").first()).toBeAttached();
    await expect(progress).toContainText(/\d/);
    await expect(progress).toContainText(/MB|GB|%/);

    checkForErrors();
});

test("source info icon shows tooltip without navigating", async ({ page, checkForErrors }) => {
    await page.goto("/files/playwright%20+%20files/");
    await expect(page).toHaveTitle("Graham's Filebrowser - Files - playwright-files");

    const pwFiles = page.getByRole("link", { name: "playwright + files", exact: true });
    await expect(pwFiles).toBeVisible();

    const infoIcon = pwFiles.locator(".tooltip-info-icon");
    await expect(infoIcon).toBeVisible();

    const urlBefore = page.url();
    await infoIcon.click();

    await expect(page).toHaveURL(urlBefore);
    await expect(page.locator(".floating-tooltip")).toBeVisible();
    await expect(page.locator(".floating-tooltip .index-info-table")).toBeVisible();

    checkForErrors();
});

test("navigation mode has no source card", async ({ page, checkForErrors }) => {
    await page.goto("/files/playwright%20+%20files/");
    await expect(page).toHaveTitle("Graham's Filebrowser - Files - playwright-files");

    // Icon-mode ToggleSwitch keeps the checkbox visually hidden; click the visible track.
    await page.locator(".sidebar-mode-toggle label.switch").click();

    await expect(page.locator(".navigation-source-card")).toHaveCount(0);
    await expect(page.locator(".file-tree-container")).toBeVisible();

    checkForErrors();
});

test("check sidebar Tools link is formatted correctly", async ({ page, checkForErrors }) => {
    await page.goto("/files/playwright%20+%20files/");
    const tools = page.getByRole("link", { name: "Tools", exact: true });

    await expect(tools).toBeVisible();
    await expect(tools).toHaveAttribute("href", /\/tools\/?$/);
    await expect(tools).toHaveClass(/action/);
    await expect(tools).toHaveClass(/button/);
    await expect(tools).toHaveClass(/sidebar-link-button/);
    await expect(tools).not.toHaveClass("active");

    const container = tools.locator(".link-container");
    await expect(container).toBeVisible();
    await expect(container.locator("i.material-symbols.link-icon")).toHaveText("build");
    await expect(container.locator("span")).toHaveText("Tools");

    // Router path must match link.target "/tools" exactly (no trailing slash) or `active` is not applied.
    await page.goto("/tools");
    await expect(tools).toHaveClass(/active/);

    checkForErrors();
});

test("Edit Links opens customize prompt; Show tools in sidebar is on", async ({ page, checkForErrors }) => {
    await page.goto("/files/playwright%20+%20files/");
    await expect(page).toHaveTitle("Graham's Filebrowser - Files - playwright-files");

    await page.getByLabel("Edit Links").click();

    const prompt = page.locator('[aria-label="SidebarLinks-prompt"]');
    await expect(prompt).toBeVisible();
    await expect(prompt.locator(".prompt-title")).toHaveText("Customize Sidebar Links");
    await expect(
        prompt.getByText("Customize the links shown in your sidebar. Drag and drop to reorder."),
    ).toBeVisible();

    const showToolsToggle = prompt.locator(".toggle-container").filter({
        hasText: "Show tools in sidebar",
    });
    await expect(showToolsToggle.locator('input[type="checkbox"]')).toBeChecked();

    await prompt.getByRole("button", { name: "Close" }).click();
    await expect(prompt).not.toBeVisible();

    checkForErrors();
});

test("docker source link goes to /files/docker; home returns to the source folders", async ({ page, checkForErrors }) => {
    await page.goto("/files/playwright%20+%20files/");
    await expect(page).toHaveTitle("Graham's Filebrowser - Files - playwright-files");

    const dockerLink = page.getByRole("link", { name: "docker", exact: true });
    await dockerLink.click();
    await expect(page).toHaveURL(/\/files\/docker\/?$/);

    await page.getByLabel("Navigate Home").click();

    await expect(page).toHaveTitle("Graham's Filebrowser - Sources");
    const sourceFolders = page.locator(".source-folders");
    await expect(sourceFolders.getByText("docker", { exact: true })).toBeVisible();
    await expect(page.getByTestId("file-actions-button")).toBeHidden();
    await sourceFolders.getByText("playwright + files", { exact: true }).click();
    await expect(page).toHaveTitle("Graham's Filebrowser - Files - playwright-files");
    await expect(page.getByTestId("file-actions-button")).toBeVisible();

    checkForErrors();
});
