import { beforeEach, describe, expect, it, vi } from "vitest";

const {
  stateMock,
  gettersMock,
  getCurrentThemeMock,
  applyUserThemeCSSMock,
} = vi.hoisted(() => ({
  stateMock: {
    route: { name: "Files" } as { name: string },
    user: { customThemeId: "" } as { customThemeId: string },
  },
  gettersMock: {
    shareHash: vi.fn(() => ""),
    isLoggedIn: vi.fn(() => true),
    isShare: vi.fn(() => false),
  },
  getCurrentThemeMock: vi.fn(),
  applyUserThemeCSSMock: vi.fn(),
}));

vi.mock("../state.ts", () => ({ state: stateMock }));
vi.mock("../eventBus.ts", () => ({ emitStateChanged: vi.fn() }));
vi.mock("@/api/viewToken.js", () => ({ setActiveViewGrantScope: vi.fn() }));
vi.mock("@/api/index.js", () => ({ resourcesApi: {}, usersApi: {} }));
vi.mock("@/api/themes.ts", () => ({
  getCurrentTheme: (...args: unknown[]) => getCurrentThemeMock(...args),
  listSelectableThemes: vi.fn(),
}));
vi.mock("@/api/settings.ts", () => ({
  getEnforcedUserDefaults: vi.fn(),
  getShareDefaultsPolicy: vi.fn(),
  getSidebarLinkDefaultsPolicy: vi.fn(),
  getToolAccessDefaultsPolicy: vi.fn(),
  getSharedMediaSettings: vi.fn(),
}));
vi.mock("@/i18n/index.ts", () => ({ detectLocale: () => "en", setLocale: vi.fn() }));
vi.mock("@/notify/index.ts", () => ({ notify: { show: vi.fn() } }));
vi.mock("@/utils/files/url.ts", () => ({ default: {} }));
vi.mock("@/utils/files/mimetype.ts", () => ({ getTypeInfo: vi.fn() }));
vi.mock("@/utils/listing/sort.ts", () => ({ sortedItems: vi.fn() }));
vi.mock("@/utils/users/sidebarCategory.ts", () => ({ isSourceSidebarCategory: vi.fn() }));
vi.mock("@/utils/ui/theme.ts", () => ({
  applyUserThemeCSS: (...args: unknown[]) => applyUserThemeCSSMock(...args),
  clearUserThemeCSS: vi.fn(),
  normalizeDarkMode: vi.fn(),
  syncEventTheme: vi.fn(),
}));
vi.mock("@/utils/transfer/uploadNavigationGuard.ts", () => ({
  cancelCloseUploadPrompt: vi.fn(),
  confirmCloseUploadPrompt: vi.fn(),
  hasCloseWithActiveUploadsPrompt: vi.fn(),
}));
vi.mock("../getters.ts", () => ({ getters: gettersMock }));

import { mutations } from "../mutations.ts";

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

describe("mutations.syncAppliedTheme", () => {
  beforeEach(() => {
    getCurrentThemeMock.mockReset();
    applyUserThemeCSSMock.mockReset();
    gettersMock.shareHash.mockReturnValue("");
    stateMock.route.name = "Files";
    stateMock.user.customThemeId = "";
  });

  it("lets the latest route CSS win when an earlier request finishes last", async () => {
    const first = deferred<{ css: string }>();
    const second = deferred<{ css: string }>();
    getCurrentThemeMock
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise);

    const firstSync = mutations.syncAppliedTheme();
    const secondSync = mutations.syncAppliedTheme();

    first.resolve({ css: "stale { color: red }" });
    await firstSync;
    expect(applyUserThemeCSSMock).not.toHaveBeenCalled();

    second.resolve({ css: "latest { color: blue }" });
    await secondSync;
    expect(applyUserThemeCSSMock).toHaveBeenCalledTimes(1);
    expect(applyUserThemeCSSMock).toHaveBeenCalledWith("latest { color: blue }");
  });

  it("does not apply CSS while remaining on ThemeRecovery", async () => {
    stateMock.route.name = "ThemeRecovery";
    getCurrentThemeMock.mockResolvedValue({ css: "recovery { color: red }" });
    await mutations.syncAppliedTheme();
    expect(applyUserThemeCSSMock).not.toHaveBeenCalled();
  });

  it("keeps bootstrap CSS when reset fails", async () => {
    getCurrentThemeMock.mockRejectedValue(new Error("reset failed"));
    await mutations.syncAppliedTheme();
    expect(applyUserThemeCSSMock).not.toHaveBeenCalled();
  });

  it("requests share theme CSS after navigating to a share", async () => {
    gettersMock.shareHash.mockReturnValue("sharehash");
    getCurrentThemeMock.mockResolvedValue({ css: "share { color: green }" });
    await mutations.syncAppliedTheme();
    expect(getCurrentThemeMock).toHaveBeenCalledWith("sharehash");
    expect(applyUserThemeCSSMock).toHaveBeenCalledWith("share { color: green }");
  });
});
