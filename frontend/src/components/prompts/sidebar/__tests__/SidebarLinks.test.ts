import { type App, type ComponentPublicInstance, createApp, nextTick } from "vue";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { createShare } from "@/api/share.ts";
import type { SidebarLink } from "@/types/settings.ts";
import type { Share } from "@/types/shares.ts";

const { shareApiCreate, eventBusEmit, closeTopPrompt, showSuccessToast, showError, syncSidebarLinkDefaultsPolicy } =
  vi.hoisted(() => ({
    shareApiCreate: vi.fn<typeof createShare>(),
    eventBusEmit: vi.fn(),
    closeTopPrompt: vi.fn(),
    showSuccessToast: vi.fn(),
    showError: vi.fn(),
    syncSidebarLinkDefaultsPolicy: vi.fn(),
  }));

vi.mock("@/api/share.ts", () => ({
    createShare: shareApiCreate,
  }));

vi.mock("@/store", () => ({
  mutations: {
    closeTopPrompt,
    syncSidebarLinkDefaultsPolicy,
    updateCurrentUser: vi.fn(),
  },
}));

vi.mock("@/store/eventBus", () => ({
  eventBus: {
    emit: eventBusEmit,
  },
}));

vi.mock("@/notify", () => ({
  notify: {
    showSuccessToast,
    showError,
  },
}));

vi.mock("@/components/sidebar/SidebarLinksEditor.vue", () => ({
  default: {
    name: "SidebarLinksEditor",
    props: ["embedded", "mode", "shareData", "showPromptActions"],
    emits: ["save", "cancel"],
    template: "<div />",
  },
}));

import SidebarLinks from "../SidebarLinks.vue";

interface SidebarLinksProps {
  context: "share";
  shareData: { hash: string; sidebarLinks: SidebarLink[] };
}

interface SidebarLinksVm extends ComponentPublicInstance {
  saveLinks(payload: { links: SidebarLink[]; showToolsInSidebar: boolean }): Promise<void>;
}

let app: App | undefined;
let root: HTMLElement | undefined;

function mountSidebarLinks(props: SidebarLinksProps): SidebarLinksVm {
  root = document.createElement("div");
  document.body.append(root);
  app = createApp(SidebarLinks, { ...props });
  app.config.globalProperties.$t = (key: string) => key;
  return app.mount(root) as SidebarLinksVm;
}

afterEach(() => {
  app?.unmount();
  app = undefined;
  root?.remove();
  root = undefined;
  vi.clearAllMocks();
});

describe("SidebarLinks prompt", () => {
  it("updates Share Defaults via eventBus without calling createShare", async () => {
    const links: SidebarLink[] = [{ name: "Docs", category: "custom", target: "https://example.com", icon: "link" }];
    const instance = mountSidebarLinks({
      context: "share",
      shareData: {
        hash: "share-defaults",
        sidebarLinks: [],
      },
    });
    await nextTick();

    await instance.saveLinks({ links, showToolsInSidebar: false });

    expect(shareApiCreate).not.toHaveBeenCalled();
    expect(eventBusEmit).toHaveBeenCalledWith("shareSidebarLinksUpdated", {
      hash: "share-defaults",
      sidebarLinks: links,
    });
    expect(closeTopPrompt).toHaveBeenCalledTimes(1);
    expect(showError).not.toHaveBeenCalled();
  });

  it("updates unsaved new share via eventBus without calling createShare", async () => {
    const links: SidebarLink[] = [{ name: "Docs", category: "custom", target: "https://example.com", icon: "link" }];
    const instance = mountSidebarLinks({
      context: "share",
      shareData: {
        hash: "new",
        sidebarLinks: [],
      },
    });
    await nextTick();

    await instance.saveLinks({ links, showToolsInSidebar: false });

    expect(shareApiCreate).not.toHaveBeenCalled();
    expect(eventBusEmit).toHaveBeenCalledWith("shareSidebarLinksUpdated", {
      hash: "new",
      sidebarLinks: links,
    });
    expect(closeTopPrompt).toHaveBeenCalledTimes(1);
    expect(showError).not.toHaveBeenCalled();
  });

  it("persists sidebar links via createShare for an existing share hash", async () => {
    shareApiCreate.mockResolvedValue({} as Share);
    const links: SidebarLink[] = [{ name: "Docs", category: "custom", target: "https://example.com", icon: "link" }];
    const instance = mountSidebarLinks({
      context: "share",
      shareData: {
        hash: "abc123",
        sidebarLinks: [],
      },
    });
    await nextTick();

    await instance.saveLinks({ links, showToolsInSidebar: false });

    expect(shareApiCreate).toHaveBeenCalledWith({
      hash: "abc123",
      sidebarLinks: links,
    });
    expect(eventBusEmit).toHaveBeenCalledWith("shareSidebarLinksUpdated", {
      hash: "abc123",
      sidebarLinks: links,
    });
    expect(closeTopPrompt).toHaveBeenCalledTimes(1);
    expect(showError).not.toHaveBeenCalled();
  });
});
