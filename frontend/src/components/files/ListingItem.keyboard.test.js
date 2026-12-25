import { afterEach, describe, expect, it, vi } from "vitest";
import { createApp, h } from "vue";

const { downloadFiles } = vi.hoisted(() => ({ downloadFiles: vi.fn() }));
vi.mock("@/utils/download.js", () => ({ default: downloadFiles }));
vi.mock("@/store", async () => {
  const { reactive } = await import("vue");
  const store = reactive({ selected: [], user: { quickDownload: true, viewMode: "list" }, shareInfo: {}, req: {} });
  return {
    state: store,
    getters: { viewMode: () => store.user.viewMode, isShare: () => false, sourcePermissions: () => ({}), getTime: () => "" },
    mutations: { resetSelected: vi.fn(), addSelected: vi.fn() },
  };
});
vi.mock("@/components/files/Icon.vue", async () => {
  const vue = await import("vue");
  return { default: { render: () => vue.h("i") } };
});
import { state } from "@/store/index.ts";
import ListingItem from "./ListingItem.vue";

describe("ListingItem Download control keyboard access", () => {
  let app;
  afterEach(() => {
    app?.unmount();
    document.body.replaceChildren();
    vi.clearAllMocks();
  });

  function mountDownload(viewMode) {
    state.user.viewMode = viewMode;
    const el = document.body.appendChild(document.createElement("div"));
    app = createApp({ render: () => h(ListingItem, { name: "notes.txt", path: "/notes.txt", source: "data", index: 0 }) });
    app.config.globalProperties.$t = (key) => key;
    app.mount(el);
    return el.querySelector('[aria-label="Download"]');
  }

  // A held key repeats keydown until keyup; the repeats must not start another download or reach the listing
  function hold(key, target) {
    const outside = vi.fn();
    window.addEventListener("keydown", outside);
    const events = [false, true, true].map((repeat) => {
      const event = new KeyboardEvent("keydown", { key, repeat, bubbles: true, cancelable: true });
      target.dispatchEvent(event);
      return event;
    });
    const beforeRelease = downloadFiles.mock.calls.length;
    target.dispatchEvent(new KeyboardEvent("keyup", { key, bubbles: true, cancelable: true }));
    window.removeEventListener("keydown", outside);
    expect(outside).not.toHaveBeenCalled();
    return { prevented: events.map((event) => event.defaultPrevented), beforeRelease };
  }

  // Enter acts on the first keydown, Space on release like a native button
  it.each([
    ["Enter", 1],
    [" ", 0],
  ])("starts one download while %j is held on the row's control", (key, beforeRelease) => {
    const control = mountDownload("list");
    expect(hold(key, control)).toEqual({ prevented: [true, true, true], beforeRelease });
    expect(downloadFiles).toHaveBeenCalledOnce();
  });

  // The gallery control is a native button: the browser clicks it on Enter and again on each repeat
  it("leaves the first Enter to the gallery button and cancels the repeats", () => {
    const control = mountDownload("gallery");
    expect(control.tagName).toBe("BUTTON");
    expect(hold("Enter", control).prevented).toEqual([false, true, true]);
  });
});
