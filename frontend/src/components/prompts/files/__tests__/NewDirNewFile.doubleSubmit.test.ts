import { type App, type Component, type ComponentPublicInstance, createApp } from "vue";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { post as postResource } from "@/api/resources.ts";

const { post, mutations, state } = vi.hoisted(() => ({
  post: vi.fn<typeof postResource>(),
  mutations: { closeTopPrompt: vi.fn(), showPrompt: vi.fn(), setReload: vi.fn() },
  state: {
    req: { path: "/Example", source: "media" },
    shareInfo: null,
    pendingHighlight: null as { path: string; source: string } | null,
  },
}));

vi.mock("@/api/resources.ts", () => ({ post }));
vi.mock("@/store/index.ts", () => ({
  state,
  getters: {
    isFiles: () => true,
    isListing: () => true,
    isShare: () => false,
    shareHash: () => "",
    currentPromptName: () => "new-dir",
  },
  mutations,
}));
vi.mock("@/utils/files/url.ts", () => ({
  default: {
    joinPath: (parent: string, name: string) => (parent.endsWith("/") ? `${parent}${name}` : `${parent}/${name}`),
  },
}));
vi.mock("@/notify/index.ts", () => ({ notify: { showSuccess: vi.fn(), showError: vi.fn() } }));
vi.mock("@/notify/notificationActions.ts", () => ({ goToItemNotificationButton: vi.fn() }));
vi.mock("@/components/ui/feedback/LoadingSpinner.vue", () => ({ default: { render: () => null } }));

import NewDir from "../NewDir.vue";
import NewFile from "../NewFile.vue";

type PostResult = Awaited<ReturnType<typeof postResource>>;

interface PromptVm extends ComponentPublicInstance {
  name: string;
  creating: boolean;
  submit(event: Pick<Event, "preventDefault">): Promise<void>;
}

interface NewDirVm extends PromptVm {
  createDirectory(overwrite?: boolean): Promise<void>;
}

interface NewFileVm extends PromptVm {
  createFile(overwrite?: boolean): Promise<void>;
}

const event = { preventDefault() {} };
let app: App | undefined;
let root: HTMLElement | undefined;

function mount<T extends PromptVm>(component: Component): T {
  root = document.createElement("div");
  document.body.append(root);
  app = createApp(component);
  app.config.globalProperties.$t = (key: string) => key;
  app.directive("focus", {});
  return app.mount(root) as T;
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
    const { promise, resolve } = Promise.withResolvers<PostResult>();
    post.mockReturnValueOnce(promise);
    const vm = mount<NewDirVm>(NewDir);
    vm.name = "Photos";

    const first = vm.submit(event);
    const second = vm.submit(event);

    expect(post).toHaveBeenCalledTimes(1);
    expect(vm.creating).toBe(true);
    resolve({} as PostResult);
    await Promise.all([first, second]);
    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0]?.[1]).toBe("/Example/Photos/");
  });

  it("NewFile sends only one create request when submit fires twice while creating", async () => {
    const { promise, resolve } = Promise.withResolvers<PostResult>();
    post.mockReturnValueOnce(promise);
    const vm = mount<NewFileVm>(NewFile);
    vm.name = "notes.txt";

    const first = vm.submit(event);
    const second = vm.submit(event);

    expect(post).toHaveBeenCalledTimes(1);
    expect(vm.creating).toBe(true);
    resolve({} as PostResult);
    await Promise.all([first, second]);
    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0]?.[1]).toBe("/Example/notes.txt");
  });

  it("still allows the replace-rename overwrite retry, which calls create directly while creating", async () => {
    post.mockResolvedValue({} as PostResult);
    const dir = mount<NewDirVm>(NewDir);
    dir.name = "Photos";
    dir.creating = true;
    await dir.createDirectory(true);
    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0]?.[3]).toBe(true);
    app?.unmount();
    root?.remove();

    post.mockClear();
    post.mockResolvedValue({} as PostResult);
    const file = mount<NewFileVm>(NewFile);
    file.name = "notes.txt";
    file.creating = true;
    await file.createFile(true);
    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0]?.[3]).toBe(true);
  });

  it("does not create when the name is empty", async () => {
    const vm = mount<NewDirVm>(NewDir);
    vm.name = "";
    await vm.submit(event);
    expect(post).not.toHaveBeenCalled();
  });
});
