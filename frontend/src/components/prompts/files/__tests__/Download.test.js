import { createApp, nextTick } from "vue";
import { afterEach, expect, it, vi } from "vitest";
import Download from "../Download.vue";
import downloadFiles from "@/utils/transfer/download.js";
import { state } from "@/store/index.ts";
import { resourcesApi } from "@/api/index.js";

vi.mock("@/api/index.js", () => ({
  resourcesApi: { download: vi.fn(), directDownloadURL: (file) => "/file" + file.path },
}));
vi.mock("@/notify/index.ts", () => ({ notify: { showSuccessToast: vi.fn(), showError: vi.fn() } }));
vi.mock("@/i18n/index.ts", async () => {
  const { default: en } = await import("@/i18n/locales/en.json");
  const { createI18n } = await import("vue-i18n");
  const i18n = createI18n({ legacy: false, locale: "en", messages: { en } });
  return { useI18n: () => i18n.global };
});
vi.mock("@/store/index.ts", () => ({
  state: { prompts: [], shareInfo: {} },
  getters: { viewMode: () => "list", isShare: () => Boolean(state.shareInfo.hash) },
  mutations: {
    showPrompt: (prompt) => state.prompts.push({ ...prompt, id: 1 }),
    closeTopPrompt: () => state.prompts.pop(),
  },
}));
vi.mock("@/components/ui/feedback/ProgressBar.vue", () => ({ default: { render: () => null } }));

let app;
const files = ["one", "two"].map((name) => ({ name, source: "src", path: "/" + name }));
function mount(selection) {
  downloadFiles(selection);
  const root = document.createElement("div");
  app = createApp(Download, { ...state.prompts[0].props, promptId: 1 });
  app.mount(root);
  return root;
}

afterEach(() => {
  app?.unmount();
  state.prompts.length = 0;
  state.shareInfo = {};
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

it("recommends direct (individual) alongside archives without folder support", async () => {
  vi.stubGlobal("isSecureContext", true);
  vi.stubGlobal("showDirectoryPicker", undefined);
  const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
  const root = mount(files);
  const buttons = root.querySelectorAll(".button--block");
  expect(buttons[0].querySelector("span").textContent).toBe("direct (individual)");
  expect(buttons[0].querySelector("em").textContent).toBe("recommended");
  expect(root.querySelectorAll("em")).toHaveLength(1);
  buttons[0].click();
  await nextTick();
  expect(click).toHaveBeenCalledTimes(2);
  expect(root.querySelectorAll("a")).toHaveLength(2);
});

it("keeps the archive choices for folders without a picker", () => {
  vi.stubGlobal("isSecureContext", false);
  const root = mount([{ ...files[0], type: "directory" }]);
  expect(root.querySelectorAll(".button--block")).toHaveLength(2);
  expect(root.querySelector("em")).toBeNull();
  root.querySelector("button").click();
  expect(resourcesApi.download).toHaveBeenCalledWith("zip", expect.any(Array), "");
});

it("returns to the format choices when the picker is cancelled", async () => {
  vi.stubGlobal("isSecureContext", true);
  const pick = vi.fn().mockRejectedValue(new DOMException("", "AbortError"));
  vi.stubGlobal("showDirectoryPicker", pick);
  const root = mount(files);
  const buttons = [...root.querySelectorAll(".button--block")];
  expect(buttons.map((b) => (b.querySelector("span") ?? b).textContent.trim())).toEqual([
    "direct", "direct (individual)", "zip", "tar.gz",
  ]);
  expect(buttons[0].querySelector("em").textContent).toBe("recommended");
  expect(root.querySelectorAll("em")).toHaveLength(1);
  const notice = root.querySelector("dialog");
  // jsdom exposes the open property without native modal methods.
  notice.showModal = () => { notice.open = true; };
  notice.close = () => { notice.open = false; };
  expect(notice.open).toBe(false);
  buttons[0].click();
  expect(notice.open).toBe(true);
  expect(notice.textContent).toContain("Downloads/FileBrowser");
  notice.querySelector("button").click();
  expect(notice.open).toBe(false);
  expect(pick).not.toHaveBeenCalled();
  buttons[0].click();
  notice.querySelector("[autofocus]").click();
  expect(notice.open).toBe(false);
  await nextTick();
  await vi.waitFor(() => expect(root.querySelectorAll(".button--block:enabled")).toHaveLength(4));
  expect(pick).toHaveBeenCalledOnce();
  expect(root.querySelector("a")).toBeNull();
  const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
  buttons[1].click();
  expect(click).toHaveBeenCalledTimes(2);
  expect(pick).toHaveBeenCalledOnce();
});

it("offers only archives when the share limits downloads", () => {
  vi.stubGlobal("isSecureContext", true);
  vi.stubGlobal("showDirectoryPicker", vi.fn());
  state.shareInfo = { hash: "abc", downloadsLimited: true };
  const labels = () => [...mount(files).querySelectorAll(".button--block")].map((b) => (b.querySelector("span") ?? b).textContent.trim());
  expect(labels()).toEqual(["zip", "tar.gz"]);
  app.unmount();
  state.prompts.length = 0;
  state.shareInfo = { hash: "abc", downloadsLimited: false };
  expect(labels()).toEqual(["direct", "direct (individual)", "zip", "tar.gz"]);
});

it("hides separate downloads for mixed selections", () => {
  vi.stubGlobal("isSecureContext", true);
  vi.stubGlobal("showDirectoryPicker", vi.fn());
  const root = mount([...files, { name: "folder", path: "/folder/", type: "directory" }]);
  expect(root.querySelectorAll(".button--block")).toHaveLength(3);
  expect(root.querySelector(".button--block em").textContent).toBe("recommended");
});
