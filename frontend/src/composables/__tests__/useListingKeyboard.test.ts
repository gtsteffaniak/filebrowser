import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createApp, defineComponent, h, nextTick, ref, type App } from "vue";
import type { fileListItemIndex } from "@/store/types.ts";
import type { VirtualListingHandle } from "@/utils/listing/virtualListing.ts";

const { state, mutations, getters, router, typeAhead } = vi.hoisted(() => ({
  typeAhead: { process: vi.fn((): { matches: Array<{ index: number }>; nextPos: number } => ({ matches: [], nextPos: 0 })) },
  state: {
    selected: [] as number[],
    isSearchActive: false,
    route: { path: "/x" },
    shareInfo: { hash: "" },
    req: { path: "/a/b", source: "data", items: [] as unknown[] },
  },
  mutations: {
    resetSelected: vi.fn(),
    addSelected: vi.fn(),
    selectAllItems: vi.fn(),
    showPrompt: vi.fn(),
  },
  getters: {
    currentPromptName: () => "",
    isCardView: vi.fn(() => false),
    isShare: () => false,
    getFirstSelected: vi.fn(),
  },
  router: { push: vi.fn() },
}));
vi.mock("@/store", () => ({ state, mutations, getters }));
vi.mock("@/router", () => ({ router }));
vi.mock("@/utils", () => ({
  url: { removeLastDir: () => "/a", buildItemUrl: (source: string, path: string) => `/files/${source}${path}` },
}));
vi.mock("@/utils/download", () => ({ default: vi.fn() }));
vi.mock("@/api", () => ({ resourcesApi: { getPreviewURL: vi.fn() } }));
vi.mock("@/utils/listingTypeAhead.js", () => ({
  isTypeAheadSessionActive: () => false,
  processTypeAheadKey: () => typeAhead.process(),
  resetTypeAheadSession: vi.fn(),
}));
vi.mock("@/composables/useListingClipboard", () => ({
  useListingClipboard: () => ({ copyCut: vi.fn() }),
}));
import { useListingKeyboard } from "../useListingKeyboard.ts";

const items = [
  { index: 0, name: "a", path: "/a", type: "file", source: "data" },
  { index: 1, name: "b", path: "/b", type: "file", source: "data" },
] as fileListItemIndex[];

let options: Partial<Parameters<typeof useListingKeyboard>[0]> = {};
const Host = defineComponent({
  setup() {
    const container = ref<HTMLElement | null>(null);
    useListingKeyboard({
      container,
      items: () => items,
      isActive: () => true,
      canModify: () => true,
      ...options,
    });
    return () => h("div", { ref: container });
  },
});

const press = (key: string, target: EventTarget = document.body, init: KeyboardEventInit = {}) => {
  const event = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true, ...init });
  target.dispatchEvent(event);
  return event;
};
const ctrl = (key: string, target: EventTarget) => {
  const event = new KeyboardEvent("keydown", { key, ctrlKey: true, bubbles: true, cancelable: true });
  Object.defineProperty(event, "which", { value: key.toUpperCase().charCodeAt(0) });
  target.dispatchEvent(event);
};

describe("useListingKeyboard", () => {
  let host: HTMLElement;
  let app: App;
  const mount = (opts: typeof options = {}) => {
    options = opts;
    app = createApp(Host);
    app.mount(host);
  };

  beforeEach(() => {
    vi.clearAllMocks();
    state.selected = [];
    state.req.items = [];
    vi.useFakeTimers();
    host = document.createElement("div");
    document.body.appendChild(host);
  });

  afterEach(() => {
    app.unmount();
    host.remove();
    vi.useRealTimers();
  });

  it("selects the first item on an arrow key when nothing is selected", () => {
    mount();
    press("ArrowDown");
    expect(mutations.addSelected).toHaveBeenCalledWith(0);
  });

  it("moves the selection to the next item", () => {
    state.selected = [0];
    mount();
    press("ArrowDown");
    expect(mutations.addSelected).toHaveBeenCalledWith(1);
  });

  it("does nothing while its view is not the active one", () => {
    mount({ isActive: () => false });
    press("ArrowDown");
    expect(mutations.addSelected).not.toHaveBeenCalled();
  });

  // The advanced search page has text fields: keys typed in them must stay theirs.
  it("can ignore keys typed in text fields", () => {
    state.selected = [0];
    mount({ ignoreEditableTargets: true });
    const input = document.createElement("input");
    host.appendChild(input);
    press("ArrowDown", input);
    ctrl("a", input);
    expect(mutations.addSelected).not.toHaveBeenCalled();
    expect(mutations.selectAllItems).not.toHaveBeenCalled();

    press("ArrowDown");
    ctrl("a", document.body);
    expect(mutations.addSelected).toHaveBeenCalledWith(1);
    expect(mutations.selectAllItems).toHaveBeenCalledOnce();
  });

  it("handles keys typed in text fields by default", () => {
    state.selected = [0];
    mount();
    const input = document.createElement("input");
    host.appendChild(input);
    press("ArrowDown", input);
    expect(mutations.addSelected).toHaveBeenCalledWith(1);
  });

  it("goes to the parent folder on Backspace unless parent navigation is off", () => {
    mount();
    press("Backspace");
    expect(router.push).toHaveBeenCalledWith({ path: "/files/data/a" });

    app.unmount();
    vi.clearAllMocks();
    mount({ parentNavigation: false });
    const event = press("Backspace");
    expect(router.push).not.toHaveBeenCalled();
    expect(event.defaultPrevented).toBe(false);
  });

  it("opens the selected item on Enter", () => {
    state.selected = [0];
    getters.getFirstSelected.mockReturnValue({ source: "data", path: "/a/x" });
    mount();
    press("Enter");
    expect(router.push).toHaveBeenCalledWith({ path: "/files/data/a/x" });
  });

  it.each(["a", "button"])("leaves Enter to a focused <%s> outside the listing items", (tag) => {
    state.selected = [0];
    getters.getFirstSelected.mockReturnValue(items[0]);
    mount();
    const control = document.createElement(tag);
    if (control instanceof HTMLAnchorElement) control.href = "/";
    host.appendChild(control);
    control.focus();

    expect(press("Enter", control).defaultPrevented).toBe(false);
    expect(router.push).not.toHaveBeenCalled();
  });

  it("lets the view consume Escape before clearing the selection", () => {
    mount({ onEscape: () => true });
    press("Escape");
    expect(mutations.resetSelected).not.toHaveBeenCalled();

    app.unmount();
    mount({ onEscape: () => false });
    press("Escape");
    expect(mutations.resetSelected).toHaveBeenCalledOnce();
  });

  it("asks for confirmation on Delete only when the selection can be modified", () => {
    state.selected = [0];
    state.req.items = [{ path: "/a", source: "data", type: "file", size: 1, modified: "", created: "", hasPreview: false }];
    mount({ canModify: () => false });
    press("Delete");
    expect(mutations.showPrompt).not.toHaveBeenCalled();

    app.unmount();
    mount({ canModify: () => true });
    press("Delete");
    expect(mutations.showPrompt).toHaveBeenCalledWith(expect.objectContaining({ name: "delete" }));
  });

  describe("with virtual scrolling", () => {
    const makeVirtual = (overrides: Partial<VirtualListingHandle> = {}): VirtualListingHandle => ({
      isActive: () => true,
      scrollToIndex: vi.fn(() => true),
      moveVertical: vi.fn(() => null),
      hitTest: vi.fn(() => null),
      ...overrides,
    });

    beforeEach(() => {
      vi.useFakeTimers();
    });
    afterEach(() => {
      vi.useRealTimers();
      getters.isCardView.mockReturnValue(false);
    });

    it("asks the listing where an up/down arrow goes in a grid, the target may not be rendered", () => {
      getters.isCardView.mockReturnValue(true);
      state.selected = [3];
      const virtual = makeVirtual({ moveVertical: vi.fn(() => 41) });
      mount({ virtual });
      press("ArrowDown");
      expect(virtual.moveVertical).toHaveBeenCalledWith(3, 1);
      expect(mutations.addSelected).toHaveBeenCalledWith(41);
      vi.advanceTimersByTime(60);
      expect(virtual.scrollToIndex).toHaveBeenCalledWith(41, { behavior: "smooth", block: "nearest" });

      press("ArrowUp");
      expect(virtual.moveVertical).toHaveBeenLastCalledWith(3, -1);
    });

    it("stays where it is when there is nothing further", () => {
      getters.isCardView.mockReturnValue(true);
      state.selected = [0];
      const virtual = makeVirtual();
      mount({ virtual });
      press("ArrowUp");
      expect(mutations.addSelected).not.toHaveBeenCalled();
      expect(mutations.resetSelected).not.toHaveBeenCalled();
    });

    it("scrolls to a selection made with Left/Right and on a list through the listing", () => {
      state.selected = [0];
      const virtual = makeVirtual();
      mount({ virtual });
      press("ArrowDown"); // list view: next item in the array
      expect(mutations.addSelected).toHaveBeenCalledWith(1);
      vi.advanceTimersByTime(60);
      expect(virtual.scrollToIndex).toHaveBeenCalledWith(1, { behavior: "smooth", block: "nearest" });
      expect(virtual.moveVertical).not.toHaveBeenCalled();
    });

    function selectedRow() {
      const row = document.createElement("a");
      row.className = "listing-item";
      row.dataset.index = "1";
      row.tabIndex = 0;
      row.setAttribute("aria-selected", "true");
      row.scrollIntoView = vi.fn();
      return row;
    }

    it("focuses the item type-ahead found after virtual scrolling renders it", async () => {
      typeAhead.process.mockReturnValueOnce({ matches: [{ index: 1 }], nextPos: 0 });
      const row = selectedRow();
      const virtual = makeVirtual({
        scrollToIndex: vi.fn(() => {
          void nextTick().then(() => host.appendChild(row));
          return true;
        }),
      });
      mount({ virtual, container: ref(host) });
      press("b");
      expect(mutations.addSelected).toHaveBeenCalledWith(1);
      await vi.advanceTimersByTimeAsync(60);
      expect(virtual.scrollToIndex).toHaveBeenCalledWith(1, { behavior: "smooth", block: "nearest" });
      expect(document.activeElement).toBe(row);
    });

    // The scroll margin comes with the selected style, so the row is aligned again once that applies
    it("aligns a rendered row again once it is selected", async () => {
      state.selected = [0];
      const virtual = makeVirtual();
      mount({ virtual, container: ref(host) });
      const row = host.appendChild(selectedRow());

      press("ArrowDown");
      expect(virtual.scrollToIndex).toHaveBeenCalledWith(1, { behavior: "smooth", block: "nearest" });
      await vi.advanceTimersByTimeAsync(0);
      expect(row.scrollIntoView).toHaveBeenCalledWith({ behavior: "smooth", block: "nearest", inline: "nearest" });
    });

    it("moves focus from a link to the selected row when the listing renders everything", async () => {
      state.selected = [0];
      const virtual = makeVirtual({ isActive: () => false });
      mount({ virtual, container: ref(host) });
      const home = host.appendChild(document.createElement("a"));
      home.href = "/";
      const row = host.appendChild(selectedRow());
      home.focus();

      press("ArrowDown", home);
      await vi.advanceTimersByTimeAsync(60);
      expect(virtual.scrollToIndex).not.toHaveBeenCalled();
      expect(row.scrollIntoView).toHaveBeenCalledWith({ behavior: "smooth", block: "nearest", inline: "nearest" });
      expect(document.activeElement).toBe(row);
    });

    it("select all does not depend on what is rendered", () => {
      const virtual = makeVirtual();
      mount({ virtual });
      ctrl("a", document.body);
      expect(mutations.selectAllItems).toHaveBeenCalledOnce();
    });
  });
});
