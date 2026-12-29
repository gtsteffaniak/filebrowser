import type { Locator, Page } from "@playwright/test";
import { expect, test } from "../test-setup.ts";
import {
    ACCESS_SOURCE_RULES_AFTER_DOCKER_SETUP,
    sortAccessRules,
    type AccessRuleExpectation,
} from "./access-behavior-fixture.ts";
import {
    closeUserEditPreferences,
    expandUserEditSourceScope,
    globalPermissionCheckbox,
    openUserEdit,
    openUserEditPreferences,
    userEditScopeBlock,
} from "./user-edit-helpers.ts";

/**
 * Snapshot of the settings Playwright docker fixture after BoltDB → SQLite migration.
 * Tweak these objects if the intended post-migration state changes.
 */

const EXPECTED_ADMIN_SIDEBAR_LINKS = [
    "playwright + files",
    "docker",
    "access",
    "Tools",
] as const;

const ADMIN_SOURCE_SIDEBAR_LINKS = ["playwright + files", "docker", "access"] as const;

const EXPECTED_USERS = [
    "admin",
    "basic",
    "graham",
    "testuser1",
] as const;

const SOURCE_SIDEBAR_URLS: Record<(typeof ADMIN_SOURCE_SIDEBAR_LINKS)[number], RegExp> = {
    "playwright + files": /\/files\/playwright%20(?:%2B|\+)%20files\/?$/,
    docker: /\/files\/docker\/?$/,
    access: /\/files\/access\/?$/,
};

interface SourceFilePerms {
    view: boolean;
    download: boolean;
    modify: boolean;
    create: boolean;
    delete: boolean;
}

interface UserExpectation {
    username: string;
    global: {
        administrator: boolean;
        shareFiles: boolean;
        apiTokens: boolean;
        realtime: boolean;
        lockPassword: boolean;
    };
    loginMethod: string;
    sources: Record<string, SourceFilePerms>;
    scopePaths: Record<string, string>;
    absentSources?: string[];
}

const ALL_SOURCES = ["playwright + files", "docker", "access"] as const;

const DEFAULT_SOURCE_PERMS: SourceFilePerms = {
    view: true,
    download: true,
    modify: false,
    create: false,
    delete: false,
};

const GRAHAM_SOURCE_PERMS: SourceFilePerms = {
    view: true,
    download: true,
    modify: true,
    create: true,
    delete: false,
};

function sourcePermissionsForAllSources(
    overrides?: Partial<SourceFilePerms>,
): Record<string, SourceFilePerms> {
    const perms = { ...DEFAULT_SOURCE_PERMS, ...overrides };
    return Object.fromEntries(ALL_SOURCES.map((name) => [name, { ...perms }]));
}

function sourcePermissionsForSources(
    sourceNames: readonly string[],
    perms: SourceFilePerms,
): Record<string, SourceFilePerms> {
    return Object.fromEntries(sourceNames.map((name) => [name, { ...perms }]));
}

function scopePathsForAllSources(scope = "/"): Record<string, string> {
    return Object.fromEntries(ALL_SOURCES.map((name) => [name, scope]));
}

function scopePathsForSources(
    entries: Array<[string, string]>,
): Record<string, string> {
    return Object.fromEntries(entries);
}

/** Migrated users + testuser1 (added in Dockerfile.playwright-settings). */
const EXPECTED_USER_DETAILS: UserExpectation[] = [
    {
        username: "admin",
        global: {
            administrator: true,
            shareFiles: true,
            apiTokens: true,
            realtime: false,
            lockPassword: false,
        },
        loginMethod: "Password",
        sources: sourcePermissionsForAllSources({
            view: true,
            download: true,
            modify: true,
            create: true,
            delete: true,
        }),
        scopePaths: scopePathsForAllSources("/"),
    },
    {
        username: "basic",
        global: {
            administrator: false,
            shareFiles: true,
            apiTokens: false,
            realtime: false,
            lockPassword: false,
        },
        loginMethod: "Password",
        sources: sourcePermissionsForAllSources({
            view: true,
            download: false,
            modify: false,
            create: false,
            delete: false,
        }),
        scopePaths: scopePathsForAllSources("/"),
    },
    {
        username: "graham",
        global: {
            administrator: false,
            shareFiles: false,
            apiTokens: false,
            realtime: false,
            lockPassword: false,
        },
        loginMethod: "Password",
        sources: {
            ...sourcePermissionsForSources(
                ["playwright + files", "docker"],
                GRAHAM_SOURCE_PERMS,
            ),
            // defaultEnabled access is merged on startup (v2.0.1+) with source defaults.
            access: { ...DEFAULT_SOURCE_PERMS },
        },
        scopePaths: scopePathsForSources([
            ["playwright + files", "/myfolder"],
            ["docker", "/"],
            ["access", "/"],
        ]),
    },
    {
        username: "testuser1",
        global: {
            administrator: false,
            shareFiles: false,
            apiTokens: false,
            realtime: false,
            lockPassword: false,
        },
        loginMethod: "Password",
        sources: sourcePermissionsForAllSources({
            view: true,
            download: true,
            modify: true,
            create: true,
            delete: true,
        }),
        scopePaths: scopePathsForAllSources("/"),
    },
];

interface ApiTokenExpectation {
    name: string;
    minimal: boolean;
    permissions?: Partial<Record<string, boolean>>;
}

/** Named API tokens from database.db.old (admin user). */
const EXPECTED_API_TOKENS: ApiTokenExpectation[] = [
    {
        name: "customized",
        minimal: false,
        permissions: {
            admin: true,
            share: false,
            api: false,
            realtime: false,
        },
    },
    {
        name: "full",
        minimal: true,
        permissions: {
            admin: true,
            api: true,
            share: true,
            realtime: false,
        },
    },
];

/** Access rules per source in the settings Playwright docker image. */
const EXPECTED_ACCESS_RULES: Array<[string, AccessRuleExpectation[]]> = [
    [
        "playwright + files",
        [{ path: "/text-files/bash.sh/", denyTotal: 1, allowTotal: 0 }],
    ],
    ["docker", []],
    ["access", ACCESS_SOURCE_RULES_AFTER_DOCKER_SETUP],
];

interface ShareExpectation {
    hash: string;
    path: string;
    username: string;
    allowModify: boolean;
    allowCreate: boolean;
    allowDelete: boolean;
}

/** Shares migrated from database.db.old (admin user). */
const EXPECTED_SHARES: ShareExpectation[] = [
    {
        hash: "lMhwHkF-hqCN92-QIJJZow",
        path: "/myfolder/",
        username: "admin",
        allowModify: true,
        allowCreate: true,
        allowDelete: true,
    },
    {
        hash: "dGhQi4AcMhva2Ne-7x7fvw",
        path: "/test & test.txt/",
        username: "admin",
        allowModify: false,
        allowCreate: false,
        allowDelete: false,
    },
];

async function loginAs(page: Page, username: string, password: string) {
    await page.goto("/login");
    await page.getByPlaceholder("Username").fill(username);
    await page.getByPlaceholder("Password").fill(password);
    await page.getByRole("button", { name: "Login" }).click();
    await page.waitForURL("**/files/**");
}

function sourceSidebarLink(page: Page, sourceName: string): Locator {
    return page.getByRole("link", { name: sourceName, exact: true });
}

async function expectSourceSidebarLinkWorks(page: Page, sourceName: string) {
    const link = sourceSidebarLink(page, sourceName);
    await expect(link).toBeVisible();
    await expect(link).not.toHaveClass(/disabled/);
    await expect(link.locator(".warning-icon")).toHaveCount(0);
    await link.click();
    await expect(page).toHaveURL(SOURCE_SIDEBAR_URLS[sourceName as keyof typeof SOURCE_SIDEBAR_URLS]);
}

function userRowInSettingsUsersTable(page: Page, username: string): Locator {
    return page.locator("table.settings-table tbody tr").filter({
        has: page.getByRole("cell", { name: username, exact: true }),
    });
}

function shareRowInSettingsSharesTable(page: Page, hash: string): Locator {
    return sharesTable(page).locator("tbody tr").filter({
        has: page.getByRole("cell", { name: hash, exact: true }),
        hasNot: page.locator(".settings-table__empty-cell, .settings-table__loading-cell"),
    });
}

function scopePathButton(modal: Locator, sourceName: string): Locator {
    return userEditScopeBlock(modal, sourceName).locator(".scope-path-display");
}

function sourcePermissionCheckbox(
    modal: Locator,
    sourceName: string,
    permissionLabel: string,
): Locator {
    return userEditScopeBlock(modal, sourceName)
        .locator(".source-file-permissions .toggle-container", { hasText: permissionLabel })
        .locator('input[type="checkbox"]');
}

function sharePermissionCheckbox(modal: Locator, ariaLabel: string): Locator {
    return modal.locator(`input[type="checkbox"][aria-label="${ariaLabel}"]`);
}

async function openSettingsSection(page: Page, sidebarId: string) {
    await page.goto("/settings");
    await expect(page).toHaveTitle("Graham's Filebrowser - Settings");

    const usersCard = page
        .locator(".settings-card-collapsible")
        .filter({ hasText: "User management" });

    if (sidebarId === "users-sidebar") {
        await usersCard.locator(".settings-card-collapsible-header").click();
        return;
    }

    if (sidebarId === "access-sidebar") {
        await usersCard.locator(".settings-card-collapsible-chevron").click();
        await usersCard
            .locator(".settings-card-collapsible-sub-item")
            .filter({ hasText: "Access" })
            .click();
        await expandPathRules(page);
    }
}

async function expectCheckboxState(checkbox: Locator, checked: boolean) {
    await expect(checkbox).toBeChecked({ checked });
}

function accessRulesTable(page: Page) {
    return page.getByRole("table", { name: "Path rules", exact: true });
}

async function expandPathRules(page: Page) {
    const table = accessRulesTable(page);
    if (await table.isVisible().catch(() => false)) {
        return;
    }
    await page
        .locator(".settings-group-title")
        .filter({ hasText: "Path rules" })
        .click();
    await expect(table).toBeVisible();
}

function sharesTable(page: Page) {
    return page.getByRole("table", { name: "Share management" });
}

/** Access table renders "-" for a zero count. */
function parseRuleTotal(text: string): number {
    const trimmed = text.trim();
    return trimmed === "-" ? 0 : Number(trimmed);
}

async function readAccessRuleRows(page: Page): Promise<AccessRuleExpectation[]> {
    const rows = accessRulesTable(page).locator("tbody tr").filter({
        has: page.locator("td").nth(2),
    });
    const count = await rows.count();
    const result: AccessRuleExpectation[] = [];
    for (let i = 0; i < count; i++) {
        const row = rows.nth(i);
        const cells = row.locator("td");
        result.push({
            path: ((await cells.nth(0).textContent({ timeout: 1000 })) ?? "").trim(),
            denyTotal: parseRuleTotal((await cells.nth(1).textContent({ timeout: 1000 })) ?? ""),
            allowTotal: parseRuleTotal((await cells.nth(2).textContent({ timeout: 1000 })) ?? ""),
        });
    }
    return result;
}

function accessSourceLabelPattern(sourceName: string): RegExp {
    const escaped = sourceName.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    return new RegExp(`^${escaped}(?: \\(all users\\))?$`);
}

function isSelectedAccessSource(label: string, sourceName: string): boolean {
    return accessSourceLabelPattern(sourceName).test(label.trim());
}

async function selectAccessSource(page: Page, sourceName: string) {
    const accessCard = page.locator(".card-title").filter({
        has: page.getByRole("heading", { name: "Access", exact: true }),
    });
    const sourceButton = accessCard.locator('button[aria-label="Source"]');
    const currentSource = (
        (await sourceButton.locator(".expand-dropdown-trigger-label").textContent()) ?? ""
    ).trim();
    if (isSelectedAccessSource(currentSource, sourceName)) {
        await expect(accessRulesTable(page)).not.toHaveAttribute("aria-busy", "true");
        return;
    }

    await expect(accessRulesTable(page)).not.toHaveAttribute("aria-busy", "true");
    await sourceButton.scrollIntoViewIfNeeded();
    await sourceButton.click();
    await expect(sourceButton).toHaveAttribute("aria-expanded", "true", { timeout: 15_000 });

    const listbox = page.getByRole("listbox", { name: "Source" });
    const option = listbox.getByRole("option", { name: accessSourceLabelPattern(sourceName) });
    await expect(option).toBeVisible({ timeout: 15_000 });

    const rulesLoaded = page.waitForResponse(
        (response) => {
            if (response.request().method() !== "GET" || !response.ok()) {
                return false;
            }
            try {
                return new URL(response.url()).searchParams.get("source") === sourceName;
            } catch {
                return false;
            }
        },
        { timeout: 15_000 },
    );

    await Promise.all([rulesLoaded, option.click()]);
    await expect(accessRulesTable(page)).not.toHaveAttribute("aria-busy", "true", {
        timeout: 15_000,
    });
}

function apiTokenRow(page: Page, tokenName: string): Locator {
    return page.locator("table.settings-table tbody tr").filter({
        has: page.getByRole("cell", { name: tokenName, exact: true }),
        hasNot: page.locator(".settings-table__empty-cell, .settings-table__loading-cell"),
    });
}

test.describe("Migration fixture verification", () => {
    test.describe.configure({ timeout: 60_000 });

    test("admin sidebar links exist in the correct order", async ({ page, checkForErrors }) => {
        await page.goto("/settings");
        await expect(page).toHaveTitle("Graham's Filebrowser - Settings");

        await page.goto("/files/");
        await expect(page).toHaveTitle("Graham's Filebrowser - Files - playwright-files");

        const sidebarAnchors = page.locator(".sidebar-links .inner-card > a");
        await expect(sidebarAnchors).toHaveCount(EXPECTED_ADMIN_SIDEBAR_LINKS.length);
        const sidebarLabels = await sidebarAnchors.evaluateAll((anchors) =>
            anchors.map((anchor) => anchor.getAttribute("aria-label")),
        );
        expect(sidebarLabels).toEqual([...EXPECTED_ADMIN_SIDEBAR_LINKS]);

        for (const sourceName of ADMIN_SOURCE_SIDEBAR_LINKS) {
            await page.goto("/files/");
            await expectSourceSidebarLinkWorks(page, sourceName);
        }

        const toolsLink = page.getByRole("link", { name: "Tools", exact: true });
        await page.goto("/files/");
        await expect(toolsLink).toBeVisible();
        await expect(toolsLink).not.toHaveClass(/disabled/);

        await page.getByLabel("Edit Links").click();
        const prompt = page.locator('[aria-label="SidebarLinks-prompt"]');
        await expect(prompt).toBeVisible();

        const customizeNames = await prompt.locator(".link-item .link-name").allTextContents();
        expect(customizeNames).toEqual([...EXPECTED_ADMIN_SIDEBAR_LINKS]);

        await prompt.getByRole("button", { name: "Close" }).click();
        checkForErrors();
    });

    test("all four migrated users exist with expected permissions", async ({
        page,
        checkForErrors,
    }) => {
        test.setTimeout(60000);

        await openSettingsSection(page, "users-sidebar");
        for (const username of EXPECTED_USERS) {
            await expect(userRowInSettingsUsersTable(page, username)).toHaveCount(1);
        }

        for (const expected of EXPECTED_USER_DETAILS) {
            const modal = await openUserEdit(
                page,
                userRowInSettingsUsersTable(page, expected.username),
                { username: expected.username },
            );
            const prefsModal = await openUserEditPreferences(page, modal);

            await expectCheckboxState(
                globalPermissionCheckbox(prefsModal, "Administrator"),
                expected.global.administrator,
            );
            await expectCheckboxState(
                globalPermissionCheckbox(prefsModal, "Share files"),
                expected.global.shareFiles,
            );
            await expectCheckboxState(
                globalPermissionCheckbox(prefsModal, "Create and manage long-live API tokens"),
                expected.global.apiTokens,
            );
            await expectCheckboxState(
                globalPermissionCheckbox(prefsModal, "Enable real-time connections and updates"),
                expected.global.realtime,
            );
            await expectCheckboxState(
                globalPermissionCheckbox(prefsModal, "Prevent the user from changing the password"),
                expected.global.lockPassword,
            );
            await closeUserEditPreferences(page);

            await expect(modal.locator("#loginMethod .expand-dropdown-trigger-label")).toHaveText(
                expected.loginMethod,
            );

            for (const [sourceName, sourcePerms] of Object.entries(expected.sources)) {
                const scopePath = expected.scopePaths[sourceName];
                if (scopePath === undefined) {
                    throw new Error(`Missing expected scope path for source "${sourceName}"`);
                }
                await expandUserEditSourceScope(modal, sourceName);

                await expect(scopePathButton(modal, sourceName)).toHaveText(scopePath);

                await expectCheckboxState(
                    sourcePermissionCheckbox(modal, sourceName, "Read file contents"),
                    sourcePerms.view,
                );
                await expectCheckboxState(
                    sourcePermissionCheckbox(modal, sourceName, "Download files"),
                    sourcePerms.download,
                );
                await expectCheckboxState(
                    sourcePermissionCheckbox(modal, sourceName, "Edit files"),
                    sourcePerms.modify,
                );
                await expectCheckboxState(
                    sourcePermissionCheckbox(modal, sourceName, "Create files"),
                    sourcePerms.create,
                );
                await expectCheckboxState(
                    sourcePermissionCheckbox(modal, sourceName, "Delete files"),
                    sourcePerms.delete,
                );
            }

            for (const absentSource of expected.absentSources ?? []) {
                await expect(userEditScopeBlock(modal, absentSource)).toHaveCount(0);
            }

            await modal.getByRole("button", { name: "Cancel" }).click();
            await expect(modal).not.toBeVisible();
        }

        checkForErrors();
    });

    test("migrated API tokens exist with expected properties", async ({
        page,
        checkForErrors,
    }) => {
        await page.goto("/settings");
        await expect(page).toHaveTitle("Graham's Filebrowser - Settings");

        const tokenListResponse = page.waitForResponse(
            (response) =>
                response.url().includes("/api/auth/token/list") &&
                response.status() === 200,
        );
        await page.locator("#api-sidebar").click();
        await expect(page.getByRole("heading", { name: "API Tokens" })).toBeVisible();
        const listResp = await tokenListResponse;
        const apiTokens = (await listResp.json()) as Array<{
            name: string;
            minimal?: boolean;
            Permissions?: Record<string, boolean>;
        }>;
        expect(apiTokens.map((token) => token.name).sort((a, b) => a.localeCompare(b))).toEqual(
            EXPECTED_API_TOKENS.map((token) => token.name).sort((a, b) => a.localeCompare(b)),
        );

        for (const expected of EXPECTED_API_TOKENS) {
            const apiToken = apiTokens.find((token) => token.name === expected.name);
            expect(apiToken).toBeDefined();

            if (expected.minimal) {
                expect(apiToken?.minimal).toBe(true);
                if (expected.permissions) {
                    for (const [permission, enabled] of Object.entries(expected.permissions)) {
                        expect(apiToken?.Permissions?.[permission]).toBe(enabled);
                    }
                }
            } else if (expected.permissions) {
                for (const [permission, enabled] of Object.entries(expected.permissions)) {
                    expect(apiToken?.Permissions?.[permission]).toBe(enabled);
                }
            }

            await expect(apiTokenRow(page, expected.name)).toHaveCount(1);
            const row = apiTokenRow(page, expected.name);
            await row.getByRole("button", { name: "Actions" }).click();

            const prompt = page.locator('[aria-label="ActionApi-prompt"]');
            await expect(prompt).toBeVisible();
            await expect(prompt.locator(".api-key-name")).toHaveText(expected.name);

            if (expected.minimal) {
                await expect(prompt.locator(".minimal-info")).toBeVisible();
                if (expected.permissions) {
                    await expect(prompt.locator(".permissions-grid")).toBeVisible();
                }
            } else if (expected.permissions) {
                await expect(prompt.locator(".permissions-grid")).toBeVisible();
            }

            await prompt.getByRole("button", { name: "Close" }).click();
            await expect(prompt).not.toBeVisible();
        }

        checkForErrors();
    });

    test("migrated shares exist with expected properties", async ({ page, checkForErrors }) => {
        await page.goto("/settings");
        await expect(page).toHaveTitle("Graham's Filebrowser - Settings");

        const shareListResponse = page.waitForResponse(
            (response) =>
                response.url().includes("/api/share/list") && response.status() === 200,
        );
        await page.locator("#shares-sidebar").click();
        await expect(page.getByRole("heading", { name: "Share management" })).toBeVisible();
        const listResp = await shareListResponse;
        const shares = (await listResp.json()) as Array<{ hash: string }>;
        for (const expected of EXPECTED_SHARES) {
            expect(shares.some((share) => share.hash === expected.hash)).toBe(true);
        }

        await expect(sharesTable(page)).not.toHaveAttribute("aria-busy", "true");

        for (const expected of EXPECTED_SHARES) {
            const row = shareRowInSettingsSharesTable(page, expected.hash);
            await expect(row).toHaveCount(1);
            await expect(row.locator("td").nth(1)).toHaveText(expected.path);
            await expect(row.locator("td").nth(2)).toHaveText("Permanent");
            await expect(row.locator("td").nth(4)).toHaveText(expected.username);

            await row.getByRole("button", { name: "Edit" }).click();
            const prompt = page.locator('[aria-label="share-prompt"]');
            await expect(prompt).toBeVisible();

            await expectCheckboxState(
                sharePermissionCheckbox(prompt, "allow editing files toggle"),
                expected.allowModify,
            );
            await expectCheckboxState(
                sharePermissionCheckbox(
                    prompt,
                    "allow creating and uploading files and folders toggle",
                ),
                expected.allowCreate,
            );
            await expectCheckboxState(
                sharePermissionCheckbox(prompt, "allow deleting files toggle"),
                expected.allowDelete,
            );

            await prompt.getByRole("button", { name: "Close" }).click();
            await expect(prompt).not.toBeVisible();
        }

        checkForErrors();
    });

    test("access rules exist for each source", async ({ page, checkForErrors }) => {
        await openSettingsSection(page, "access-sidebar");
        await expect(page.getByRole("heading", { name: "Access", exact: true })).toBeVisible();
        await expect(accessRulesTable(page)).not.toHaveAttribute("aria-busy", "true");

        for (const [sourceName, rules] of EXPECTED_ACCESS_RULES) {
            await selectAccessSource(page, sourceName);

            const table = accessRulesTable(page);
            await expect(table).toBeVisible();

            if (rules.length === 0) {
                await expect
                    .poll(async () => readAccessRuleRows(page))
                    .toEqual([]);
                continue;
            }

            await expect
                .poll(async () => sortAccessRules(await readAccessRuleRows(page)), {
                    timeout: 15_000,
                })
                .toEqual(sortAccessRules(rules));
        }

        checkForErrors();
    });

    test.describe("non-admin migrated users", () => {
        test.use({ storageState: { cookies: [], origins: [] } });

        test("graham login keeps scoped sources and gains defaultEnabled access", async ({
            page,
            checkForErrors,
        }) => {
            await loginAs(page, "graham", "password");
            await expect(page).toHaveTitle("Graham's Filebrowser - Files - myfolder");

            await expect(sourceSidebarLink(page, "playwright + files")).toBeVisible();
            await expect(sourceSidebarLink(page, "docker")).toBeVisible();
            // access is defaultEnabled and is merged for existing users on startup (v2.0.1+).
            await expect(sourceSidebarLink(page, "access")).toBeVisible();

            await expect(sourceSidebarLink(page, "playwright + files")).not.toHaveClass(/disabled/);
            await expect(sourceSidebarLink(page, "docker")).not.toHaveClass(/disabled/);
            await expect(sourceSidebarLink(page, "playwright + files").locator(".warning-icon")).toHaveCount(0);
            await expect(sourceSidebarLink(page, "docker").locator(".warning-icon")).toHaveCount(0);

            await expect(page.getByRole("link", { name: "copyme.txt", exact: true })).toHaveCount(0);
            await expect(page.locator('a[aria-label="3dmodels"]')).toBeVisible();

            checkForErrors();
        });
    });
});
