import { createApp } from "vue";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const { post, postPublic, mutations, state } = vi.hoisted(() => ({
  post: vi.fn(),
  postPublic: vi.fn(),
  mutations: { closeTopPrompt: vi.fn(), showPrompt: vi.fn(), setReload: vi.fn() },
  state: {
    req: { path: "/Example", source: "media" },
    shareInfo: null,
    pendingHighlight: null,
  },
}));

vi.mock("@/api/index.js", () => ({ resourcesApi: { post, postPublic } }));
vi.mock("@/store/index.ts", () => ({
  state,
  getters: {
    isFiles: () => true,
    isListing: () => true,
    isShare: () => false,
    currentPromptName: () => "new-dir",
  },
  mutations,
}));
vi.mock("@/utils/files/url.js", () => ({
  default: {
    joinPath: (parent, name) => (parent.endsWith("/") ? `${parent}${name}` : `${parent}/${name}`),
  },
}));
vi.mock("@/notify/index.ts", () => ({ notify: { showSuccess: vi.fn(), showError: vi.fn() } }));
vi.mock("@/notify/notificationActions.js", () => ({ goToItemNotificationButton: vi.fn() }));
vi.mock("@/components/ui/feedback/LoadingSpinner.vue", () => ({ default: { render: () => null } }));

import NewDir from "../NewDir.vue";
import NewFile from "../NewFile.vue";

const event = { preventDefault() {} };
let app;
let root;

function mount(component, props = {}) {
  root = document.createElement("div");
  document.body.append(root);
  app = createApp(component, props);
  app.config.globalProperties.$t = (key) => key;
  app.directive("focus", {});
  return app.mount(root);
}

describe("NewDir/NewFile double-submit guard (#3602)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    state.req = { path: "/Example", source: "media" };
    state.pendingHighlight = null;
  });

  afterEach(() => {
    app?.unmount();
    app = undefined;
    root?.remove();
    root = undefined;
  });

  it("NewDir sends only one create request when submit fires twice while creating", async () => {
    let resolvePost;
    post.mockReturnValueOnce(new Promise((resolve) => { resolvePost = resolve; }));
    const vm = mount(NewDir);
    vm.name = "Photos";

    const first = vm.submit(event);
    const second = vm.submit(event);

    expect(post).toHaveBeenCalledTimes(1);
    expect(vm.creating).toBe(true);
    resolvePost({});
    await Promise.all([first, second]);
    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0][1]).toBe("/Example/Photos/");
  });

  it("NewFile sends only one create request when submit fires twice while creating", async () => {
    let resolvePost;
    post.mockReturnValueOnce(new Promise((resolve) => { resolvePost = resolve; }));
    const vm = mount(NewFile);
    vm.name = "notes.txt";

    const first = vm.submit(event);
    const second = vm.submit(event);

    expect(post).toHaveBeenCalledTimes(1);
    expect(vm.creating).toBe(true);
    resolvePost({});
    await Promise.all([first, second]);
    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0][1]).toBe("/Example/notes.txt");
  });

  it("still allows the replace-rename overwrite retry, which calls create directly while creating", async () => {
    post.mockResolvedValue({});
    const dir = mount(NewDir);
    dir.name = "Photos";
    dir.creating = true;
    await dir.createDirectory(true);
    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0][3]).toBe(true);
    app.unmount();
    root.remove();

    post.mockClear();
    post.mockResolvedValue({});
    const file = mount(NewFile);
    file.name = "notes.txt";
    file.creating = true;
    await file.createFile(true);
    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0][3]).toBe(true);
  });

  it("does not create when the name is empty", async () => {
    const vm = mount(NewDir);
    vm.name = "";
    await vm.submit(event);
    expect(post).not.toHaveBeenCalled();
  });
});
