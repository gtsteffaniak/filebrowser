import { computed, isReactive, markRaw, nextTick, reactive, toRaw } from "vue";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { FileListItem } from "@/types/files.ts";

vi.mock("../state.ts", async () => {
  const { reactive: makeReactive } = await import("vue");
  return { state: makeReactive({ selected: [] as unknown[] }) };
});
vi.mock("../eventBus.ts", () => ({ emitStateChanged: vi.fn() }));
vi.mock("@/api/viewToken.ts", () => ({ setActiveViewGrantScope: vi.fn() }));
vi.mock("@/api/resources.ts", () => ({}));
vi.mock("@/api/users.ts", () => ({}));
vi.mock("@/api/settings.ts", () => ({
  getEnforcedUserDefaults: vi.fn(),
  getShareDefaultsPolicy: vi.fn(),
  getSidebarLinkDefaultsPolicy: vi.fn(),
  getToolAccessDefaultsPolicy: vi.fn(),
}));
vi.mock("@/i18n/index.ts", () => ({ detectLocale: () => "en", setLocale: vi.fn() }));
vi.mock("@/notify/index.ts", () => ({ notify: { show: vi.fn() } }));
vi.mock("@/utils/files/url.ts", () => ({ default: {} }));
vi.mock("@/utils/files/mimetype.ts", () => ({ getTypeInfo: vi.fn() }));
vi.mock("@/utils/listing/sort.ts", () => ({ sortedItems: vi.fn() }));
vi.mock("@/utils/users/sidebarCategory.ts", () => ({ isSourceSidebarCategory: vi.fn() }));
vi.mock("@/utils/ui/theme.ts", () => ({ syncEventTheme: vi.fn() }));
vi.mock("@/utils/transfer/uploadNavigationGuard.ts", () => ({
  cancelCloseUploadPrompt: vi.fn(),
  confirmCloseUploadPrompt: vi.fn(),
  hasCloseWithActiveUploadsPrompt: vi.fn(),
}));
vi.mock("../getters.ts", () => ({ getters: {} }));

import { state } from "../state.ts";
import { mutations } from "../mutations.ts";

const selected = () => state.selected as unknown[];

describe("mutations.removeSelected", () => {
  beforeEach(() => {
    state.selected = markRaw([]);
  });

  it("removes one entry and keeps the order of the others", () => {
    state.selected = markRaw([1, 2, 3, 4]);
    mutations.removeSelected(3);
    expect(selected()).toEqual([1, 2, 4]);
  });

  it("leaves the selection alone for an entry that is not in it, and never edits the old list", () => {
    const list = markRaw([1, 2]);
    state.selected = list;
    mutations.removeSelected(9);
    expect(selected()).toEqual([1, 2]);
    mutations.removeSelected(1);
    expect(selected()).toEqual([2]);
    expect(list).toEqual([1, 2]);
  });

  it("finds an object whether it is given plain or through the reactive state", () => {
    const item = { name: "a.txt" } as unknown as FileListItem;
    state.selected = [item];
    mutations.removeSelected(selected()[0] as FileListItem); // the reactive proxy of the object
    expect(selected()).toEqual([]);
    state.selected = [item];
    mutations.removeSelected(item); // the plain object
    expect(selected()).toEqual([]);
  });

  it("notifies what depends on the list once the result is assigned", async () => {
    state.selected = [1, 2, 3];
    const set = computed(() => new Set(selected()));
    const has = (entry: number) => set.value.has(entry);
    expect(has(2)).toBe(true);
    mutations.removeSelected(2);
    await nextTick();
    expect(has(2)).toBe(false);
    expect(has(3)).toBe(true);
  });

  it("stays fast on a reactive list with a very large selection", () => {
    state.selected = Array.from({ length: 50000 }, (_, i) => i);
    const start = performance.now();
    mutations.removeSelected(5000);
    expect(performance.now() - start).toBeLessThan(100);
    expect(selected()).toHaveLength(49999);
  });

  it("finds a reactive object that is stored in a raw array", () => {
    const item = { name: "a.txt" };
    const other = { name: "b.txt" };
    const proxy = reactive(item) as unknown as FileListItem;
    state.selected = markRaw([other, proxy] as unknown as FileListItem[]);
    mutations.removeSelected(proxy);
    expect(selected()).toEqual([other]);
    state.selected = markRaw([other, proxy] as unknown as FileListItem[]);
    mutations.removeSelected(item as unknown as FileListItem);
    expect(selected()).toEqual([other]);
    state.selected = markRaw([proxy]);
    mutations.removeSelected(reactive({ ...item }) as unknown as FileListItem);
    expect(selected()).toHaveLength(1);
  });

  it("stores a raw array, so it stays raw once it is assigned to the state", () => {
    state.selected = [1, 2, 3, 4];
    mutations.removeSelected(2);
    expect(isReactive(state.selected)).toBe(false);
    expect(state.selected).toBe(toRaw(state.selected));
    mutations.removeSelected(3);
    expect(isReactive(state.selected)).toBe(false);
    expect(selected()).toEqual([1, 4]);
  });
});

describe("mutations.addSelected", () => {
  beforeEach(() => {
    state.selected = markRaw([]);
  });

  it("adds one entry at the end without changing the old list", () => {
    const list = markRaw([1, 2]);
    state.selected = list;
    mutations.addSelected(3);
    expect(selected()).toEqual([1, 2, 3]);
    expect(list).toEqual([1, 2]);
  });

  it("stores a raw array, and notifies once it is assigned to the state", async () => {
    const count = computed(() => selected().length);
    const currentCount = () => count.value;
    expect(currentCount()).toBe(0);
    mutations.addSelected(7);
    await nextTick();
    expect(isReactive(state.selected)).toBe(false);
    expect(currentCount()).toBe(1);
  });
});
