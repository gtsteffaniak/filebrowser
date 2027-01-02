import { type App, createApp, nextTick } from "vue";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { EncodingPreview, UnarchiveOptions, UnarchiveResult } from "@/types/archive.ts";
const { unarchive, mutations } = vi.hoisted(() => ({
  unarchive: vi.fn<(opts: UnarchiveOptions) => Promise<EncodingPreview | UnarchiveResult>>(),
  mutations: { closeTopPrompt: vi.fn(), setReload: vi.fn(), updateCurrentUser: vi.fn() },
}));
vi.mock("@/api/archive.ts", () => ({ unarchive }));
vi.mock("@/store", () => ({ state: { user: { deleteAfterArchive: true } }, mutations, getters: { canCreateInSource: () => true, isShare: () => false } }));
vi.mock("@/utils/files/url.ts", () => ({ default: { removeLastDir: () => "" } }));
vi.mock("@/notify", () => ({ notify: { showSuccess: vi.fn() } }));
vi.mock("@/notify/notificationActions", () => ({ goToItemNotificationButton: vi.fn() }));
vi.mock("@/components/files/listing/FileList.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/ui/feedback/LoadingSpinner.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/ui/controls/ToggleSwitch.vue", () => ({ default: { render: () => null } }));
import Unarchive from "../Unarchive.vue";

let app: App | undefined;
let root: HTMLElement;
function query<T extends Element = HTMLElement>(selector: string): T {
  const element = root.querySelector<T>(selector);
  if (!element) throw new Error(`Missing element: ${selector}`);
  return element;
}
function mount(path = "/test.zip"): HTMLButtonElement {
  root = document.createElement("div");
  document.body.append(root);
  app = createApp(Unarchive, { item: { path, source: "media" } });
  app.config.globalProperties.$t = (key: string) => key;
  app.mount(root);
  return query<HTMLButtonElement>('button[aria-label="prompts.unarchive"]');
}
const candidates: EncodingPreview["candidates"] = [
  { encoding: "cp932", names: ["テスト/ソ.txt"] },
  { encoding: "cp437", names: ["âeâXâg/â\\.txt"] },
];

describe("ZIP filename selection", () => {
  beforeEach(() => { unarchive.mockReset(); vi.clearAllMocks(); });
  afterEach(() => { app?.unmount(); root.remove(); });
  it("preselects the suggestion, updates the preview and extracts with the user's choice", async () => {
    const { promise, resolve } = Promise.withResolvers<EncodingPreview>();
    unarchive.mockReturnValueOnce(promise);
    const extract = mount();
    expect(extract.disabled).toBe(true);
    expect(unarchive.mock.calls[0]?.[0]).toMatchObject({ preview: true, destination: "/" });
    expect(unarchive.mock.calls[0]?.[0]).not.toHaveProperty("deleteAfter");
    resolve({ suggested: "cp932", candidates });
    await vi.waitFor(() => expect(root.querySelector("select")?.value).toBe("cp932"));
    expect(query(".filename-preview").textContent).toContain("テスト/ソ.txt");
    const select = query<HTMLSelectElement>("select");
    select.value = "cp437";
    select.dispatchEvent(new Event("change"));
    await nextTick();
    expect(query(".filename-preview").textContent).toContain(candidates[1]?.names[0]);
    unarchive.mockResolvedValueOnce({} as UnarchiveResult);
    extract.click();
    await vi.waitFor(() => expect(unarchive).toHaveBeenCalledTimes(2));
    expect(unarchive.mock.calls[1]?.[0]).toMatchObject({ filenameEncoding: "cp437", deleteAfter: true });
    expect(unarchive.mock.calls[1]?.[0]).not.toHaveProperty("preview");
  });
  it("requires a choice when the encoding is ambiguous", async () => {
    unarchive.mockResolvedValue({ suggested: "", candidates });
    const extract = mount();
    await vi.waitFor(() => expect(root.querySelectorAll("select option")).toHaveLength(3));
    expect(extract.disabled).toBe(true);
    const select = query<HTMLSelectElement>("select");
    select.value = "cp932";
    select.dispatchEvent(new Event("change"));
    await nextTick();
    expect(extract.disabled).toBe(false);
  });
  it("blocks extraction on preview failure and allows retry", async () => {
    unarchive.mockRejectedValueOnce(new Error("unavailable"));
    const extract = mount();
    await vi.waitFor(() => expect(root.querySelector('[role="alert"]')?.textContent).toBe("prompts.zipEncodingError"));
    expect(extract.disabled).toBe(true);
    unarchive.mockResolvedValueOnce({ suggested: "cp932", candidates });
    query<HTMLButtonElement>(".encoding-options button").click();
    await vi.waitFor(() => expect(extract.disabled).toBe(false));
  });
  it("does not inspect tar archives", async () => {
    const extract = mount("/test.tar.gz");
    expect(unarchive).not.toHaveBeenCalled();
    expect(root.querySelector(".encoding-options")).toBeNull();
    expect(extract.disabled).toBe(false);
  });
});
