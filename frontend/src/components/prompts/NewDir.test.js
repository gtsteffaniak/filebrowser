import { createApp, nextTick } from "vue";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const { post, postPublic, mutations, state } = vi.hoisted(() => ({
  post: vi.fn(),
  postPublic: vi.fn(),
  mutations: {
    closeTopPrompt: vi.fn(),
    setReload: vi.fn(),
    showPrompt: vi.fn(),
  },
  state: {
    req: { path: "/parent/", source: "default" },
    shareInfo: null,
    pendingHighlight: null,
    prompts: [],
    user: {},
  },
}));

vi.mock("@/api/index.js", () => ({
  resourcesApi: { post, postPublic },
}));
vi.mock("@/store/index.ts", () => ({
  state,
  mutations,
  getters: {
    isFiles: () => true,
    isListing: () => true,
    isShare: () => false,
    isMobile: () => false,
    currentPromptName: () => state.prompts.at(-1)?.name || "",
    currentPrompt: () => state.prompts.at(-1) || null,
  },
}));
vi.mock("@/utils/index.ts", () => ({
  url: {
    joinPath: (base, name) => `${base.replace(/\/$/, "")}/${name}`,
  },
}));
vi.mock("@/notify/index.ts", () => ({
  notify: { showSuccess: vi.fn(), showError: vi.fn() },
}));
vi.mock("@/utils/notificationActions.js", () => ({
  goToItemNotificationButton: vi.fn(() => ({})),
}));
vi.mock("@/components/LoadingSpinner.vue", () => ({
  default: { render: () => null },
}));

import NewDir from "./NewDir.vue";
import NewFile from "./NewFile.vue";
import Prompts from "./Prompts.vue";

let app;
let root;

function mountPrompt(component, props = {}) {
  root = document.createElement("div");
  document.body.append(root);
  app = createApp(component, props);
  app.directive("focus", { mounted: (el) => el.focus() });
  app.config.globalProperties.$t = (key) => key;
  app.mount(root);
}

describe("NewDir / NewFile duplicate submit prevention (#3602)", () => {
  beforeEach(() => {
    post.mockReset();
    postPublic.mockReset();
    vi.clearAllMocks();
    state.prompts = [];
  });

  afterEach(() => {
    app?.unmount();
    root?.remove();
    app = null;
    root = null;
  });

  it("sends only one create request in NewDir when Enter keyup fires while creating", async () => {
    let resolvePost;
    post.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolvePost = resolve;
        }),
    );

    mountPrompt(NewDir);
    const input = root.querySelector('input[aria-label="New Folder Name"]');
    const createBtn = root.querySelector('button[aria-label="general.create"]');

    input.value = "Example";
    input.dispatchEvent(new Event("input"));
    await nextTick();

    createBtn.click();
    await nextTick();

    expect(createBtn.disabled).toBe(true);
    input.dispatchEvent(new KeyboardEvent("keyup", { key: "Enter", bubbles: true }));
    createBtn.click();
    await nextTick();

    expect(post).toHaveBeenCalledTimes(1);
    expect(post).toHaveBeenCalledWith("default", "/parent/Example/", "", false, undefined, {}, true);

    resolvePost();
    await vi.waitFor(() => expect(mutations.closeTopPrompt).toHaveBeenCalledTimes(1));
  });

  it("sends only one create request in NewFile when Enter keyup fires while creating", async () => {
    let resolvePost;
    post.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolvePost = resolve;
        }),
    );

    mountPrompt(NewFile);
    const input = root.querySelector('input[aria-label="FileName Field"]');
    const createBtn = root.querySelector('button[aria-label="general.create"]');

    input.value = "notes.txt";
    input.dispatchEvent(new Event("input"));
    await nextTick();

    createBtn.click();
    await nextTick();

    expect(createBtn.disabled).toBe(true);
    input.dispatchEvent(new KeyboardEvent("keyup", { key: "Enter", bubbles: true }));
    createBtn.click();
    await nextTick();

    expect(post).toHaveBeenCalledTimes(1);
    expect(post).toHaveBeenCalledWith("default", "/parent/notes.txt", "", false);

    resolvePost();
    await vi.waitFor(() => expect(mutations.closeTopPrompt).toHaveBeenCalledTimes(1));
  });

  it("skips Enter in Prompts.onDocumentKeydown when focus is in a text input, textarea, or contenteditable", () => {
    const primaryClick = vi.fn();
    state.prompts = [{ id: "p1", name: "newDir" }];
    const ctx = {
      prompts: state.prompts,
      isBlocked: () => false,
      closeTopPrompt: vi.fn(),
      findPrimaryActionButton: vi.fn(() => ({ click: primaryClick })),
      isTextEntryTarget: Prompts.methods.isTextEntryTarget,
    };

    const textInput = document.createElement("input");
    textInput.type = "text";
    const textarea = document.createElement("textarea");
    const editable = document.createElement("div");
    Object.defineProperty(editable, "isContentEditable", { value: true });
    const checkbox = document.createElement("input");
    checkbox.type = "checkbox";

    for (const target of [textInput, textarea, editable]) {
      const event = {
        key: "Enter",
        repeat: false,
        isComposing: false,
        ctrlKey: false,
        metaKey: false,
        altKey: false,
        shiftKey: false,
        defaultPrevented: false,
        target,
        preventDefault: vi.fn(),
        stopPropagation: vi.fn(),
      };
      Prompts.methods.onDocumentKeydown.call(ctx, event);
    }
    expect(primaryClick).not.toHaveBeenCalled();

    const nonTextEvent = {
      key: "Enter",
      repeat: false,
      isComposing: false,
      ctrlKey: false,
      metaKey: false,
      altKey: false,
      shiftKey: false,
      defaultPrevented: false,
      target: checkbox,
      preventDefault: vi.fn(),
      stopPropagation: vi.fn(),
    };
    Prompts.methods.onDocumentKeydown.call(ctx, nonTextEvent);
    expect(primaryClick).toHaveBeenCalledTimes(1);
  });
});
