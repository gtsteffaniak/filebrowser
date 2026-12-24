import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createApp, nextTick, type App } from "vue";

const mocks = vi.hoisted(() => ({
  share: false,
  dark: false,
  grant: vi.fn(),
  url: vi.fn(),
  open: vi.fn(),
  destroyed: vi.fn(),
  theme: vi.fn(),
  toast: vi.fn(),
  options: {} as Record<string, unknown>,
}));
vi.mock("@/store/index.ts", async () => {
  const { reactive } = await import("vue");
  return {
    state: reactive({
      req: { name: "guide.mdz", path: "/guide.mdz", source: "docs", type: "application/zip", viewToken: "existing" },
      shareInfo: { subPath: "/guide.mdz", hash: "share" },
    }),
    mutations: { setRequestViewToken: vi.fn() },
    getters: { isShare: () => mocks.share, isDarkMode: () => mocks.dark, isMobile: () => false },
  };
});
vi.mock("@/api/viewToken.js", () => ({
  ensureViewToken: mocks.grant,
  getRequestViewToken: (req: { viewToken?: string }) => req.viewToken,
  getCachedViewToken: () => undefined,
  requestViewIdentity: (req: { path: string }) => req.path,
}));
vi.mock("@/notify/index.ts", () => ({ notify: { showErrorToast: mocks.toast } }));
vi.mock("@/api/index.js", () => ({ resourcesApi: { getViewURL: mocks.url } }));
vi.mock("@/i18n/index.ts", () => ({ useI18n: () => ({ t: (key: string) => key }) }));
vi.mock("@/components/ui/feedback/LoadingSpinner.vue", () => ({ default: { render: () => null } }));
vi.mock("@mdzip/editor", () => ({
  MdzipWorkspaceView: class {
    constructor(_host: HTMLElement, options: Record<string, unknown>) { mocks.options = options; }
    open = mocks.open;
    destroy = mocks.destroyed;
    setColorScheme = mocks.theme;
  },
}));
import { state } from "@/store/index.ts";
import MdzipViewer from "../MdzipViewer.vue";

let app: App | undefined;
let host: HTMLElement;
const fetchMock = vi.fn();
const mount = () => { app = createApp(MdzipViewer); app.mount(host); };

beforeEach(() => {
  vi.clearAllMocks();
  mocks.share = false;
  mocks.dark = false;
  mocks.grant.mockResolvedValue("view-grant");
  mocks.url.mockReturnValue("https://files.test/api/resources/view");
  mocks.open.mockResolvedValue(undefined);
  state.req.path = "/guide.mdz";
  state.req.name = "guide.mdz";
  state.req.size = 2;
  fetchMock.mockImplementation(async () => new Response(new Uint8Array([80, 75])));
  vi.stubGlobal("fetch", fetchMock);
  host = document.createElement("div");
  document.body.appendChild(host);
});
afterEach(() => { app?.unmount(); host.remove(); vi.unstubAllGlobals(); });

describe("MDZip preview", () => {
  it("opens through the view API, read-only, without download permission", async () => {
    mount();
    await vi.waitFor(() => expect(mocks.open).toHaveBeenCalled());
    expect(mocks.url).toHaveBeenCalledWith("docs", "/guide.mdz", "view-grant", null, false, "application/zip");
    expect(mocks.open).toHaveBeenCalledWith(new Uint8Array([80, 75]), {
      fileName: "guide.mdz", mode: "read-only", sourceFormat: "mdz",
    });
    expect(mocks.options.initialLayout).toBe("preview");
    expect(fetchMock.mock.calls[0]?.[1].credentials).toBe("same-origin");
  });

  it("rejects oversized metadata before requesting the archive", async () => {
    state.req.size = 64 * 1024 * 1024 + 1;
    mount();
    await vi.waitFor(() => expect(host.querySelector('[role="alert"]')).not.toBeNull());
    expect(fetchMock).not.toHaveBeenCalled();
    expect(mocks.open).not.toHaveBeenCalled();
  });

  it("passes the share scope to the view API", async () => {
    mocks.share = true;
    mount();
    await vi.waitFor(() => expect(mocks.open).toHaveBeenCalled());
    expect(mocks.url).toHaveBeenCalledWith("docs", "/guide.mdz", "view-grant", { path: "/guide.mdz", hash: "share" }, false, "application/zip");
  });

  it("uses an existing token when refresh fails", async () => {
    mocks.grant.mockRejectedValue(new Error("offline"));
    mount();
    await vi.waitFor(() => expect(mocks.open).toHaveBeenCalled());
    expect(mocks.url.mock.calls[0]?.[2]).toBe("existing");
  });

  it("does not fall back to a download when there is no view grant", async () => {
    mocks.url.mockReturnValue(null);
    mount();
    await vi.waitFor(() => expect(host.querySelector('[role="alert"]')).not.toBeNull());
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it.each(["http", "archive"])("shows an error for a failed %s load", async (failure) => {
    if (failure === "http") fetchMock.mockResolvedValue({ ok: false });
    else mocks.open.mockRejectedValue(new Error("invalid zip"));
    mount();
    await vi.waitFor(() => expect(host.querySelector('[role="alert"]')).not.toBeNull());
    expect(host.querySelector('[role="status"]')).toBeNull();
  });

  it("handles libraries that report an invalid archive through onFailed", async () => {
    mocks.open.mockImplementation(async () => { (mocks.options.onFailed as () => void)(); });
    mount();
    await vi.waitFor(() => expect(host.querySelector('[role="alert"]')).not.toBeNull());
    expect(mocks.destroyed).toHaveBeenCalledTimes(1);
  });

  it("keeps the workspace usable when an embedded image fails after open", async () => {
    mount();
    await vi.waitFor(() => expect(mocks.theme).toHaveBeenCalled());
    (mocks.options.onFailed as () => void)();
    await nextTick();
    expect(host.querySelector('[role="alert"]')).toBeNull();
    expect(mocks.destroyed).not.toHaveBeenCalled();
    expect(mocks.toast).toHaveBeenCalledWith("prompts.error");
  });

  it("ignores errors reported by an old workspace after navigation", async () => {
    mount();
    await vi.waitFor(() => expect(mocks.theme).toHaveBeenCalled());
    const oldFailure = mocks.options.onFailed as () => void;
    state.req.path = "/other.mdz";
    await nextTick();
    await vi.waitFor(() => expect(mocks.open).toHaveBeenCalledTimes(2));
    oldFailure();
    await nextTick();
    expect(host.querySelector('[role="alert"]')).toBeNull();
    expect(mocks.toast).not.toHaveBeenCalled();
  });

  it("disposes a workspace whose parse completes after unmount", async () => {
    let complete!: () => void;
    mocks.open.mockReturnValue(new Promise<void>((resolve) => { complete = resolve; }));
    mount();
    await vi.waitFor(() => expect(mocks.open).toHaveBeenCalled());
    app?.unmount();
    app = undefined;
    expect(mocks.destroyed).toHaveBeenCalledTimes(1);
    complete();
    await vi.waitFor(() => expect(mocks.destroyed).toHaveBeenCalledTimes(2));
    expect(mocks.theme).not.toHaveBeenCalled();
  });

  it("blocks unresolved relative links and opens external links separately", async () => {
    mount();
    await vi.waitFor(() => expect(mocks.open).toHaveBeenCalled());
    const preventDefault = vi.fn();
    const activate = mocks.options.onLinkActivated as (event: { kind: string; preventDefault: () => void }) => void;
    activate({ kind: "relative", preventDefault });
    expect(preventDefault).toHaveBeenCalledTimes(1);
    activate({ kind: "document", preventDefault });
    expect(preventDefault).toHaveBeenCalledTimes(1);
    expect(mocks.options.externalLinks).toEqual({ target: "_blank", rel: "noopener noreferrer" });
  });

  it("aborts an old fetch on navigation and releases the workspace on unmount", async () => {
    mount();
    await vi.waitFor(() => expect(mocks.open).toHaveBeenCalledTimes(1));
    const signal = fetchMock.mock.calls[0]?.[1].signal as AbortSignal;
    state.req.path = "/other.mdz";
    await nextTick();
    await vi.waitFor(() => expect(mocks.open).toHaveBeenCalledTimes(2));
    expect(signal.aborted).toBe(true);
    app?.unmount();
    expect(fetchMock.mock.calls[1]?.[1].signal.aborted).toBe(true);
    expect(mocks.destroyed).toHaveBeenCalledTimes(2);
    app = undefined;
  });

  it("does not open a stale response after navigation", async () => {
    let release!: (response: unknown) => void;
    fetchMock.mockReturnValueOnce(new Promise((resolve) => { release = resolve; }));
    mount();
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
    state.req.path = "/other.mdz";
    await nextTick();
    await vi.waitFor(() => expect(mocks.open).toHaveBeenCalledTimes(1));
    release(new Response(new Uint8Array(0)));
    await new Promise((resolve) => { setTimeout(resolve, 10); });
    expect(mocks.open).toHaveBeenCalledTimes(1);
  });
});
