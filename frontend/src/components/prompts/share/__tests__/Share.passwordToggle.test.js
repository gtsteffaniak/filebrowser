/** biome-ignore-all lint/correctness/noUnresolvedImports: false positives */

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createApp, nextTick } from "vue";

const { shareApiMock, storeMock } = vi.hoisted(() => ({
  shareApiMock: {
    getShares: vi.fn(),
    createShare: vi.fn(),
    removeShare: vi.fn(),
    updateSharePath: vi.fn(),
  },
  storeMock: {
    state: {
      req: { path: "/test.txt", items: [] },
      selected: [],
      isSearchActive: false,
      user: { locale: "en", allowCustomShareURL: false },
      sources: { info: {} },
      shareDefaultsPolicy: { values: {}, enforced: {} },
    },
    getters: {
      isListing: () => false,
      isFiles: () => true,
    },
    mutations: {
      showPrompt: vi.fn(),
      closeTopPrompt: vi.fn(),
    },
  },
}));

vi.mock("@/store/index.ts", () => storeMock);
vi.mock("@/api/share.ts", () => (shareApiMock));
vi.mock("@/notify/index.ts", () => ({
  notify: { showError: vi.fn(), showSuccessToast: vi.fn() },
}));
vi.mock("@/store/eventBus.ts", () => ({
  eventBus: { on: vi.fn(), off: vi.fn(), emit: vi.fn() },
}));
vi.mock("@/components/ui/tooltip/HelpTooltipIcon.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/ui/Table.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/settings/ActivityViewerButton.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/share/ShareOptionsForm.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/ui/controls/ExpandDropdown.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/files/listing/FileList.vue", () => ({ default: { render: () => null } }));

import Share from "../Share.vue";

let app;
let root;

async function mountShare(props = {}) {
  root = document.createElement("div");
  document.body.append(root);
  app = createApp(Share, {
    item: { path: "/docs/file.txt", source: "default", name: "file.txt", isDir: false, type: "file" },
    ...props,
  });
  app.config.globalProperties.$t = (key) => key;
  app.config.globalProperties.$route = { params: {} };
  app.directive("focus", {});
  const vm = app.mount(root);
  await Promise.resolve();
  await nextTick();
  return vm;
}

function unmountShare() {
  app?.unmount();
  app = undefined;
  root?.remove();
  root = undefined;
}

function getPasswordInput() {
  return root.querySelector('input[autocomplete="new-password"]');
}

function getToggleButton() {
  return root.querySelector('input[autocomplete="new-password"] + button');
}

describe("Share dialog password visibility toggle", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    shareApiMock.getShares.mockResolvedValue([]);
  });

  afterEach(() => {
    unmountShare();
  });

  it("hides the password by default and toggles visibility on click in create mode", async () => {
    const vm = await mountShare();

    const input = getPasswordInput();
    const button = getToggleButton();

    expect(input).not.toBeNull();
    expect(button).not.toBeNull();
    expect(input.type).toBe("password");
    expect(button.getAttribute("aria-label")).toBe("general.show");
    expect(button.getAttribute("aria-pressed")).toBe("false");
    expect(button.textContent.trim()).toBe("visibility");

    vm.password = "s3cr3t!";
    await nextTick();

    button.click();
    await nextTick();

    expect(input.type).toBe("text");
    expect(input.value).toBe("s3cr3t!");
    expect(button.getAttribute("aria-label")).toBe("general.hide");
    expect(button.getAttribute("aria-pressed")).toBe("true");
    expect(button.textContent.trim()).toBe("visibility_off");

    button.click();
    await nextTick();

    expect(input.type).toBe("password");
    expect(input.value).toBe("s3cr3t!");
    expect(button.getAttribute("aria-label")).toBe("general.show");
    expect(button.getAttribute("aria-pressed")).toBe("false");
    expect(button.textContent.trim()).toBe("visibility");
  });

  it("works in edit mode when the share has no existing password", async () => {
    await mountShare({
      editing: true,
      link: {
        hash: "abc123",
        path: "/docs/file.txt",
        source: "default",
        hasPassword: false,
        expire: 0,
      },
    });

    const input = getPasswordInput();
    const button = getToggleButton();

    expect(input).not.toBeNull();
    expect(button).not.toBeNull();
    expect(input.type).toBe("password");

    button.click();
    await nextTick();
    expect(input.type).toBe("text");
    expect(button.textContent.trim()).toBe("visibility_off");

    button.click();
    await nextTick();
    expect(input.type).toBe("password");
    expect(button.textContent.trim()).toBe("visibility");
  });

  it("works in edit mode after clicking Change on a password-protected share", async () => {
    await mountShare({
      editing: true,
      link: {
        hash: "abc123",
        path: "/docs/file.txt",
        source: "default",
        hasPassword: true,
        expire: 0,
      },
    });

    expect(getPasswordInput()).toBeNull();

    const changeButton = root.querySelector(".password-change-section button");
    expect(changeButton).not.toBeNull();
    changeButton.click();
    await nextTick();

    const input = getPasswordInput();
    const toggleButton = getToggleButton();

    expect(input).not.toBeNull();
    expect(toggleButton).not.toBeNull();
    expect(input.type).toBe("password");

    toggleButton.click();
    await nextTick();
    expect(input.type).toBe("text");

    toggleButton.click();
    await nextTick();
    expect(input.type).toBe("password");
  });

  it("resets password visibility to hidden when reopening the dialog", async () => {
    await mountShare();
    getToggleButton().click();
    await nextTick();
    expect(getPasswordInput().type).toBe("text");

    unmountShare();
    await mountShare();

    expect(getPasswordInput().type).toBe("password");
    expect(getToggleButton().getAttribute("aria-pressed")).toBe("false");
    expect(getToggleButton().textContent.trim()).toBe("visibility");
  });

  it("resets password visibility when switching to edit another link", async () => {
    const vm = await mountShare();
    getToggleButton().click();
    await nextTick();
    expect(getPasswordInput().type).toBe("text");

    vm.editLink({
      hash: "xyz789",
      path: "/docs/file.txt",
      source: "default",
      hasPassword: false,
      expire: 0,
    });
    await nextTick();

    expect(getPasswordInput().type).toBe("password");
    expect(getToggleButton().textContent.trim()).toBe("visibility");
  });
});
