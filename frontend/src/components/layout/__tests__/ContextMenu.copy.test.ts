import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createApp, h, type App } from "vue";
import type { FileListItem } from "@/types/files.ts";
import { resourcesApi } from "@/api/index.js";
import { copyToClipboard } from "@/utils/browser/clipboard.js";
import downloadFiles from "@/utils/transfer/download.js";

const { store } = vi.hoisted(() => ({
  store: {
    share: false,
    loggedIn: true,
    shareType: "normal",
    creatable: [] as string[],
    scopes: [{ name: "data", scope: "/team" }, { name: "inbox", scope: "/" }],
    permissions: { view: true, download: true, modify: false, create: false, delete: false },
  },
}));

vi.mock("@/store", () => ({
  state: {
    selected: [],
    multiple: false,
    isSearchActive: false,
    shareInfo: { hash: "test-share", get shareType() { return store.shareType; } },
    navigation: {},
    sources: { current: "data" },
    req: { items: [], source: "data", path: "/" },
    user: {
      get scopes() {
        return store.scopes;
      },
    },
  },
  mutations: {
    setContextMenuHasItems: vi.fn(),
    closeHovers: vi.fn(),
    closeTopPrompt: vi.fn(),
    showPrompt: vi.fn(),
  },
  getters: {
    isShare: () => store.share,
    canCreateInSource: (source: string) => store.creatable.includes(source),
    globalPermissions: () => ({}),
    sourcePermissions: () => store.permissions,
    currentPromptName: () => "ContextMenu",
    currentPrompt: () => ({ props: {} }),
    currentTool: () => null,
    currentView: () => "listingView",
    isMobile: () => false,
    isAdmin: () => false,
    isLoggedIn: () => store.loggedIn,
    isPreviewView: () => false,
    isSplitViewActive: () => false,
  },
}));
vi.mock("@/i18n/index.ts", () => ({
  default: { global: { t: (key: string) => key } },
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock("vue-router", () => ({ useRouter: () => ({ push: vi.fn(), replace: vi.fn() }) }));
vi.mock("@/api", () => ({
  resourcesApi: { getDownloadURLPublic: vi.fn(), getSourceDownloadURL: vi.fn() },
  shareApi: {},
  usersApi: {},
}));
vi.mock("@/notify", () => ({ notify: {} }));
vi.mock("@/utils/ui/tooltipHelp.ts", () => ({ hideInteractiveTooltip: vi.fn(), showHoverTooltip: vi.fn() }));
vi.mock("@/utils/files/url.js", () => ({ default: {} }));
vi.mock("@/utils/files/url.js", () => ({ goToItem: vi.fn(), getParentDir: vi.fn(), removeLastDir: vi.fn() }));
vi.mock("@/utils/browser/clipboard", () => ({ copyToClipboard: vi.fn() }));
vi.mock("@/utils/transfer/download", () => ({ default: vi.fn() }));
vi.mock("@/utils/browser/nativeShare", () => ({ canNativeShare: () => false, nativeShareFile: vi.fn() }));
vi.mock("@/utils/files/mimetype", () => ({
  isRichTextPreviewMimeType: () => false,
  getTypeInfoFromExt: () => ({ materialSymbol: "", classes: "" }),
  isMediaRequest: () => false,
}));
import ContextMenu from "../ContextMenu.vue";

let app: App | null = null;
let host: HTMLElement | null = null;

const file = { name: "a.txt", path: "/a.txt", source: "data" };
function offeredIcons(permissions: Partial<typeof store.permissions>, items: FileListItem[] = [file]): string[] {
  store.permissions = { view: true, download: false, modify: false, create: false, delete: false, ...permissions };
  host = document.createElement("div");
  document.body.append(host);
  app = createApp({
    render: () => h(ContextMenu, { items }),
  });
  app.mount(host);
  return [...host.querySelectorAll("#context-menu .action > i")].map((el) => el.textContent ?? "");
}

describe("ContextMenu Copy", () => {
  beforeEach(() => {
    store.share = false;
    store.loggedIn = true;
    store.shareType = "normal";
    vi.clearAllMocks();
    vi.mocked(resourcesApi.getDownloadURLPublic).mockReturnValue("https://example.org/public");
    vi.mocked(resourcesApi.getSourceDownloadURL).mockReturnValue("https://example.org/private");
    store.creatable = ["inbox"];
  });

  afterEach(() => {
    app?.unmount();
    host?.remove();
    app = null;
    host = null;
  });

  it("is offered in a read-only source, since copying only reads it", () => {
    expect(offeredIcons({ download: true, modify: false })).toContain("file_copy");
  });

  const linkSelector = '[aria-label="buttons.copyDownloadLink"]';
  it.each([false, true])("uses the share URL even when logged in: %s", (loggedIn) => {
    store.share = true;
    store.loggedIn = loggedIn;
    const path = "/nested/文件 #&+%.txt";
    offeredIcons({ download: true }, [{ ...file, path }]);
    document.querySelector<HTMLButtonElement>(linkSelector)?.click();
    expect(resourcesApi.getDownloadURLPublic).toHaveBeenCalledWith(expect.objectContaining({ hash: "test-share" }), [path]);
    expect(copyToClipboard).toHaveBeenCalledWith("https://example.org/public");
    expect(downloadFiles).not.toHaveBeenCalled();
  });

  it.each([false, true])("copies a directory link without downloading it (share: %s)", (share) => {
    store.share = share;
    offeredIcons({ download: true }, [{ ...file, path: "/docs/", type: "directory" }]);
    document.querySelector<HTMLButtonElement>(linkSelector)?.click();
    expect(copyToClipboard).toHaveBeenCalledWith(share ? "https://example.org/public" : "https://example.org/private");
    if (!share) expect(resourcesApi.getSourceDownloadURL).toHaveBeenCalledWith("data", "/team", "/docs/");
    expect(downloadFiles).not.toHaveBeenCalled();
  });

  it.each([
    { name: "upload only", shareType: "upload" },
    { name: "multiple files", items: [file, { ...file, path: "/b.txt" }] },
    { name: "download disabled", download: false },
    { name: "private listing without login", share: false },
    { name: "private download disabled", loggedIn: true, share: false, download: false },
    { name: "missing source scope", loggedIn: true, share: false, items: [{ ...file, source: "unknown" }] },
  ])("hides the download link for $name", ({ items, download = true, loggedIn = false, share = true, shareType = "normal" }) => {
    store.share = share;
    store.shareType = shareType;
    store.loggedIn = loggedIn;
    offeredIcons({ download }, items);
    expect(document.querySelector(linkSelector)).toBeNull();
  });

  it("is hidden when no source accepts the copy", () => {
    store.creatable = [];
    expect(offeredIcons({ download: true, modify: false })).not.toContain("file_copy");
  });

  it("is hidden without download", () => {
    expect(offeredIcons({ download: false, modify: true })).not.toContain("file_copy");
  });

  it("in a share, still requires modify, which the server checks for every change", () => {
    store.share = true;
    expect(offeredIcons({ download: true, modify: false })).not.toContain("file_copy");
    app?.unmount();
    host?.remove();
    expect(offeredIcons({ download: true, modify: true })).toContain("file_copy");
  });
});
