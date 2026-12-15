// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { createApp, nextTick } from "vue";

const { resourcesApi, store, notify } = vi.hoisted(() => ({
  resourcesApi: {
    post: vi.fn(),
    postPublic: vi.fn(),
  },
  store: {
    state: {
      req: { path: "/Example", source: "default" },
      shareInfo: {},
      pendingHighlight: null,
      prompts: [{ id: 1, name: "new-dir" }],
    },
    getters: {
      isFiles: () => true,
      isListing: () => true,
      isShare: () => false,
      currentPromptName: () => "new-dir",
      currentPrompt: () => ({ id: 1, name: "new-dir" }),
    },
    mutations: {
      setReload: vi.fn(),
      closeTopPrompt: vi.fn(),
      showPrompt: vi.fn(),
    },
  },
  notify: {
    showSuccess: vi.fn(),
  },
}));

vi.mock("@/api/index.js", () => ({ resourcesApi }));
vi.mock("@/store/index.ts", () => store);
vi.mock("@/notify/index.ts", () => ({ notify }));
vi.mock("@/utils/notificationActions.js", () => ({
  goToItemNotificationButton: vi.fn(),
}));
vi.mock("@/components/LoadingSpinner.vue", () => ({
  default: { render: () => null },
}));

import NewDir from "./NewDir.vue";
import NewFile from "./NewFile.vue";
import Prompts from "./Prompts.vue";

let app: ReturnType<typeof createApp> | undefined;

afterEach(() => {
  app?.unmount();
  app = undefined;
  document.body.replaceChildren();
  vi.clearAllMocks();
});

describe("prompt single-submission on Enter and in-flight create", () => {
  it("submits NewDir only once on Enter keydown/keyup and while directory creation is in progress", async () => {
    const { promise, resolve } = Promise.withResolvers<void>();
    resourcesApi.post.mockReturnValue(promise);

    const root = document.createElement("div");
    document.body.append(root);
    app = createApp(NewDir, { promptId: 1 });
    app.config.globalProperties.$t = (key: string) => key;
    app.directive("focus", {});
    app.mount(root);

    const input = root.querySelector<HTMLInputElement>('input[aria-label="New Folder Name"]');
    const createBtn = root.querySelectorAll<HTMLButtonElement>(".card-actions button")[1];
    if (!input || !createBtn) throw new Error("Missing NewDir controls");

    const methods = Prompts.methods;
    if (!methods) throw new Error("Missing Prompts methods");
    const promptCtx = {
      prompts: [{ id: 1 }],
      isBlocked: () => false,
      closeTopPrompt: vi.fn(),
      findPrimaryActionButton: () => (createBtn.disabled ? null : createBtn),
    };
    const onWindowKeydown = (event: KeyboardEvent) => methods.onDocumentKeydown.call(promptCtx, event);
    window.addEventListener("keydown", onWindowKeydown);

    try {
      input.value = "MyFolder";
      input.dispatchEvent(new Event("input"));
      await nextTick();

      const keydown = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true });
      input.dispatchEvent(keydown);
      expect(keydown.defaultPrevented).toBe(true);
      input.dispatchEvent(new KeyboardEvent("keyup", { key: "Enter", bubbles: true }));
      createBtn.click();
      input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }));
      await nextTick();

      expect(resourcesApi.post).toHaveBeenCalledTimes(1);
      expect(resourcesApi.post).toHaveBeenCalledWith("default", "/Example/MyFolder/", "", false, undefined, {}, true);
      expect(createBtn.disabled).toBe(true);

      resolve();
      await promise;
      await nextTick();
      expect(createBtn.disabled).toBe(false);
    } finally {
      window.removeEventListener("keydown", onWindowKeydown);
    }
  });

  it("submits NewFile only once on Enter keydown/keyup and while file creation is in progress", async () => {
    const { promise, resolve } = Promise.withResolvers<void>();
    resourcesApi.post.mockReturnValue(promise);

    const root = document.createElement("div");
    document.body.append(root);
    app = createApp(NewFile, { promptId: 1 });
    app.config.globalProperties.$t = (key: string) => key;
    app.directive("focus", {});
    app.mount(root);

    const input = root.querySelector<HTMLInputElement>('input[aria-label="FileName Field"]');
    const createBtn = root.querySelectorAll<HTMLButtonElement>(".card-actions button")[1];
    if (!input || !createBtn) throw new Error("Missing NewFile controls");

    const methods = Prompts.methods;
    if (!methods) throw new Error("Missing Prompts methods");
    const promptCtx = {
      prompts: [{ id: 1 }],
      isBlocked: () => false,
      closeTopPrompt: vi.fn(),
      findPrimaryActionButton: () => (createBtn.disabled ? null : createBtn),
    };
    const onWindowKeydown = (event: KeyboardEvent) => methods.onDocumentKeydown.call(promptCtx, event);
    window.addEventListener("keydown", onWindowKeydown);

    try {
      input.value = "notes.txt";
      input.dispatchEvent(new Event("input"));
      await nextTick();

      const keydown = new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true });
      input.dispatchEvent(keydown);
      expect(keydown.defaultPrevented).toBe(true);
      input.dispatchEvent(new KeyboardEvent("keyup", { key: "Enter", bubbles: true }));
      createBtn.click();
      await nextTick();

      expect(resourcesApi.post).toHaveBeenCalledTimes(1);
      expect(createBtn.disabled).toBe(true);

      resolve();
      await promise;
      await nextTick();
      expect(createBtn.disabled).toBe(false);
    } finally {
      window.removeEventListener("keydown", onWindowKeydown);
    }
  });

  it("preserves document-level Enter primary click for prompts without local Enter handlers", () => {
    const methods = Prompts.methods;
    if (!methods) throw new Error("Missing Prompts methods");
    const primaryClick = vi.fn();
    const primary = document.createElement("button");
    primary.addEventListener("click", primaryClick);

    const ctx = {
      prompts: [{ id: 1 }],
      isBlocked: () => false,
      closeTopPrompt: vi.fn(),
      findPrimaryActionButton: () => primary,
    };

    const textInput = document.createElement("input");
    textInput.type = "text";
    document.body.append(textInput);

    const handledEvent = new KeyboardEvent("keydown", { key: "Enter", cancelable: true });
    handledEvent.preventDefault();
    Object.defineProperty(handledEvent, "target", { value: textInput });
    methods.onDocumentKeydown.call(ctx, handledEvent);
    expect(primaryClick).not.toHaveBeenCalled();

    const unhandledEvent = new KeyboardEvent("keydown", { key: "Enter", cancelable: true });
    Object.defineProperty(unhandledEvent, "target", { value: textInput });
    methods.onDocumentKeydown.call(ctx, unhandledEvent);
    expect(primaryClick).toHaveBeenCalledTimes(1);
  });
});
