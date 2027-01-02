import { afterEach, describe, expect, it, vi } from "vitest";
import { type App, type Component, createApp, h } from "vue";
import type { PublicShareInfo } from "@/types/shares.ts";

const { mockState } = vi.hoisted(() => ({ mockState: {} as { shareInfo?: Partial<PublicShareInfo>; req?: object } }));
vi.mock("@/store", () => ({ state: mockState, getters: { getTime: () => "" } }));
vi.mock("@/api/resources.ts", () => ({}));
vi.mock("qrcode.vue", () => ({ default: { render: () => null } }));
import FilesShareInfo from "../ShareInfoBanner.vue";
import PromptShareInfo from "@/components/prompts/share/ShareInfo.vue";

const publicShareInfo = {
  hash: "abc",
  shareType: "normal",
  title: "Shared folder",
  bannerUrl: "https://example.com/logo.svg",
  shareURL: "https://example.com/public/share/abc",
};

function render(component: Component, props: { hash?: string; token?: string } = {}) {
  const el = document.createElement("div");
  const app = createApp({ render: () => h(component, props) });
  app.config.globalProperties.$t = (key: string) => key;
  app.mount(el);
  return { el, app };
}

describe("share banner for public visitors", () => {
  let mounted: { el: HTMLElement; app: App } | undefined;
  afterEach(() => mounted?.app.unmount());

  it("sidebar share info shows the banner from bannerUrl", () => {
    Object.assign(mockState, { shareInfo: { ...publicShareInfo }, req: {} });
    mounted = render(FilesShareInfo, { hash: "abc", token: "" });
    const img = mounted.el.querySelector(".banner img");
    expect(img).not.toBeNull();
    expect(img?.getAttribute("src")).toBe(publicShareInfo.bannerUrl);
  });

  it("share info prompt shows the banner from bannerUrl", () => {
    Object.assign(mockState, { shareInfo: { ...publicShareInfo }, req: {} });
    mounted = render(PromptShareInfo);
    const img = mounted.el.querySelector(".banner img");
    expect(img).not.toBeNull();
    expect(img?.getAttribute("src")).toBe(publicShareInfo.bannerUrl);
  });

  it("no banner block when the share has no banner", () => {
    Object.assign(mockState, { shareInfo: { ...publicShareInfo, bannerUrl: "" }, req: {} });
    mounted = render(FilesShareInfo, { hash: "abc", token: "" });
    expect(mounted.el.querySelector(".banner")).toBeNull();
  });
});
