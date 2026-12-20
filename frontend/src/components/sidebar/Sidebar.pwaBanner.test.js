import { afterEach, describe, expect, it, vi } from "vitest";
import { createApp, h, nextTick } from "vue";

vi.mock("@/store", () => ({
  state: { sidebar: { isResizing: false }, user: { permissions: {} }, prompts: [] },
  getters: { isSettings: () => false, isMobile: () => false, isSidebarVisible: () => true, sidebarWidth: () => 20 },
  mutations: { setSeenUpdate: vi.fn() },
}));
vi.mock("@/utils/pwaInstall.js", async () => {
  const { ref } = await import("vue");
  return { installAvailable: ref(true), promptInstall: vi.fn() };
});
vi.mock("./General.vue", () => ({ default: { render: () => null } }));
vi.mock("./Settings.vue", () => ({ default: { render: () => null } }));
import Sidebar from "./Sidebar.vue";

describe("Sidebar install banner", () => {
  let app;
  afterEach(() => {
    app?.unmount();
    document.body.replaceChildren();
    localStorage.clear();
  });

  // Like a native button, so the repeats of a held Space cannot reach the search shortcut once the banner is gone
  it("closes on the release of Space", async () => {
    const el = document.body.appendChild(document.createElement("div"));
    app = createApp({ render: () => h(Sidebar) });
    app.config.globalProperties.$t = (key) => key;
    app.mount(el);
    const [close, ...others] = el.querySelectorAll('.release-banner [aria-label="close-banner"]');
    expect(others).toHaveLength(0);
    const outside = vi.fn();
    document.addEventListener("keydown", outside);

    for (const repeat of [false, true]) {
      const event = new KeyboardEvent("keydown", { key: " ", repeat, bubbles: true, cancelable: true });
      close.dispatchEvent(event);
      expect(event.defaultPrevented).toBe(true);
      await nextTick();
      expect(close.isConnected).toBe(true);
    }
    close.dispatchEvent(new KeyboardEvent("keyup", { key: " ", bubbles: true }));
    await nextTick();
    document.removeEventListener("keydown", outside);

    expect(outside).not.toHaveBeenCalled();
    expect(close.isConnected).toBe(false);
    expect(localStorage.getItem("pwaInstallDismissed")).toBe("true");
  });
});
