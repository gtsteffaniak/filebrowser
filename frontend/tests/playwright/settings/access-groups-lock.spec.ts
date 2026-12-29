import { expect, test, expectLockTooltipOnRowHover } from "../test-setup.ts";

test("config-locked accessGroups disable delete and file actions", async ({
  page,
  checkForErrors,
}) => {
  test.setTimeout(20000);

  try {
    await page.goto("/settings");
    await expect(page).toHaveTitle("Graham's Filebrowser - Settings");

    const usersCard = page
      .locator(".settings-card-collapsible")
      .filter({ hasText: "User management" });
    await usersCard.locator(".settings-card-collapsible-chevron").click();
    await usersCard
      .locator(".settings-card-collapsible-sub-item")
      .filter({ hasText: "Access" })
      .click();

    const table = page.getByRole("table", { name: "Source access", exact: true });
    await expect(table).toBeVisible();
    const adminRow = table.locator("tr").filter({ hasText: "Administrators" }).first();
    await expect(adminRow).toBeVisible();
    await expect(adminRow.locator("i.material-symbols").filter({ hasText: "lock" })).toBeVisible();
    await expect(adminRow.getByRole("button", { name: "Delete" })).toBeDisabled();

    await adminRow.getByRole("button", { name: "Edit" }).click();
    const prompt = page.locator('div[aria-label="source-binding-prompt"]');
    await expect(prompt).toBeVisible();

    const downloadRow = prompt.locator(".item").filter({ hasText: "Download files" });
    await expect(downloadRow).toBeVisible();
    await expectLockTooltipOnRowHover(
      page,
      downloadRow,
      "This setting is set in the config file and cannot be changed here.",
    );

    let actionPutCount = 0;
    await page.route("**/api/access/sources/**/bindings**", async (route) => {
      if (route.request().method() === "PUT") {
        const raw = route.request().postData() || "";
        if (raw.includes('"download":false') || raw.includes('"read":false')) {
          actionPutCount += 1;
        }
      }
      await route.continue();
    });

    const valueInput = downloadRow.locator(".toggle-row--value input[type='checkbox']");
    const valueSwitch = downloadRow.locator(".toggle-row--value label.switch");
    await expect(valueInput).toBeDisabled();
    await valueSwitch.click({ force: true });
    await expect.poll(() => actionPutCount).toBe(0);
    expect(await valueInput.isChecked()).toBe(true);
  } finally {
    checkForErrors();
  }
});
