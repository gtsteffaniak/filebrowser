import { type App, createApp, nextTick } from "vue";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { PromptButton } from "@/components/prompts/Generic.vue";

const { trashApi, mutations, notify, permissions } = vi.hoisted(() => ({
  trashApi: { list: vi.fn(), restore: vi.fn(), remove: vi.fn(), empty: vi.fn() },
  mutations: { closeTopPrompt: vi.fn(), setReload: vi.fn(), showPrompt: vi.fn() },
  notify: { showError: vi.fn(), showSuccessToast: vi.fn() },
  permissions: { create: true, delete: true },
}));
vi.mock("@/api/index.js", () => ({ trashApi }));
vi.mock("@/store/index.ts", () => ({
  state: { user: { username: "alice", locale: "en" } },
  mutations,
  getters: { sourcePermissions: () => permissions },
}));
vi.mock("@/notify/index.ts", () => ({ notify }));
vi.mock("@/i18n/index.ts", () => ({
  useI18n: () => ({ t: (key: string) => key }),
  toStandardLocale: (locale: string) => locale,
}));
vi.mock("@/components/ui/feedback/LoadingSpinner.vue", () => ({ default: { render: () => null } }));
vi.mock("@/composables/listing/useListingVirtualization.ts", () => ({
  useListingVirtualization: ({ groups }: { groups: () => { count: number; at: (i: number) => unknown }[] }) => ({
    group: () => {
      const [group] = groups();
      return { style: {}, items: Array.from({ length: group?.count ?? 0 }, (_, i) => group?.at(i)) };
    },
  }),
}));
import Trash from "../Trash.vue";

const items = ["a", "b"].map((name) => ({
  id: `id-${name}`,
  name,
  path: `/docs/${name}`,
  isDir: false,
  size: 1,
  deletedAt: "2026-01-01T00:00:00Z",
}));

let app: App | undefined;
let root: HTMLElement;

const button = (label: string) => root.querySelector(`button[aria-label="${label}"]`) as HTMLButtonElement;
const checkboxes = () => [...root.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')];

async function mount() {
  root = document.createElement("div");
  document.body.append(root);
  app = createApp(Trash, { source: "files" });
  app.mount(root);
  await vi.waitFor(() => expect(trashApi.list).toHaveBeenCalled());
  await nextTick();
}

async function toggle(index: number) {
  checkboxes()[index]?.dispatchEvent(new Event("change"));
  await nextTick();
}

/** Clicks the confirming button of the last prompt that was shown. */
function confirmPrompt() {
  const prompt = mutations.showPrompt.mock.lastCall?.[0] as { props: { buttons: PromptButton[] } };
  prompt.props.buttons.at(-1)?.action?.();
}

describe(Trash, () => {
  it("clears the selection when reloading fails", async () => {
    await mount();
    await toggle(0);
    expect(button("trash.restore").disabled).toBe(false);
    trashApi.restore.mockResolvedValueOnce({ succeeded: [], failed: [{ id: "id-a", message: "failed" }] });
    trashApi.list.mockRejectedValueOnce(new Error("offline"));
    button("trash.restore").click();
    await vi.waitFor(() => expect(root.textContent).toContain("offline"));
    expect(button("trash.restore").disabled).toBe(true);
  });

  beforeEach(() => {
    vi.resetAllMocks();
    Object.assign(permissions, { create: true, delete: true });
    trashApi.list.mockResolvedValue({ items, retentionDays: 0 });
  });
  afterEach(() => {
    app?.unmount();
    root.remove();
  });

  it("restores only the selected items and reloads the listing", async () => {
    trashApi.restore.mockResolvedValue({ succeeded: ["id-b"], failed: [] });
    await mount();
    expect(button("trash.restore").disabled).toBe(true);
    await toggle(2);
    button("trash.restore").click();
    await vi.waitFor(() => expect(mutations.setReload).toHaveBeenCalledWith(true));
    expect(trashApi.restore).toHaveBeenCalledWith("files", [items[1]], false);
    expect(notify.showSuccessToast).toHaveBeenCalledWith("trash.restored");
  });

  it("offers to recreate missing folders, for the affected items only", async () => {
    trashApi.restore.mockResolvedValueOnce({
      succeeded: ["id-a"],
      failed: [{ id: "id-b", code: "parentMissing", message: "gone" }],
    });
    trashApi.restore.mockResolvedValueOnce({ succeeded: ["id-b"], failed: [] });
    await mount();
    await toggle(0);
    button("trash.restore").click();
    await vi.waitFor(() => expect(mutations.showPrompt).toHaveBeenCalled());
    expect(notify.showError).not.toHaveBeenCalled();
    confirmPrompt();
    expect(trashApi.restore).toHaveBeenLastCalledWith("files", [items[1]], true);
  });

  it("shows other failures on the item", async () => {
    trashApi.restore.mockResolvedValue({ succeeded: [], failed: [{ id: "id-a", code: "exists", message: "taken" }] });
    await mount();
    await toggle(1);
    button("trash.restore").click();
    await vi.waitFor(() => expect(root.textContent).toContain("taken"));
    expect(notify.showError).toHaveBeenCalled();
    expect(mutations.showPrompt).not.toHaveBeenCalled();
    expect(mutations.setReload).not.toHaveBeenCalled();
  });

  it("asks before deleting or emptying", async () => {
    trashApi.remove.mockResolvedValue({ succeeded: ["id-a"], failed: [] });
    trashApi.empty.mockResolvedValue({ succeeded: ["id-a", "id-b"], failed: [] });
    await mount();
    await toggle(1);
    button("trash.deletePermanently").click();
    expect(trashApi.remove).not.toHaveBeenCalled();
    confirmPrompt();
    expect(trashApi.remove).toHaveBeenCalledWith("files", ["id-a"]);
    // Wait for the reload that follows an operation
    await vi.waitFor(() => expect(trashApi.list).toHaveBeenCalledTimes(2));
    await nextTick();
    button("trash.emptyTrash").click();
    expect(trashApi.empty).not.toHaveBeenCalled();
    confirmPrompt();
    expect(trashApi.empty).toHaveBeenCalledWith("files");
  });

  it("disables what the user is not permitted to do", async () => {
    Object.assign(permissions, { create: false, delete: false });
    await mount();
    await toggle(0);
    for (const label of ["trash.restore", "trash.deletePermanently", "trash.emptyTrash"]) {
      expect(button(label).disabled).toBe(true);
    }
  });
});
