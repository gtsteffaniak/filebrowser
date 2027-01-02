import { beforeEach, describe, expect, it, vi } from "vitest";

const { store } = vi.hoisted(() => ({ store: { share: false, reqSource: "" } }));
vi.mock("@/store", () => ({
  state: {
    get req() {
      return { source: store.reqSource };
    },
  },
  mutations: {},
  getters: { isShare: () => store.share },
}));
vi.mock("@/store/eventBus", () => ({ eventBus: { on: vi.fn(), off: vi.fn() } }));
vi.mock("@/api/resources.ts", () => ({}));
vi.mock("@/utils/ui/buttons", () => ({ default: {} }));
vi.mock("@/utils/transfer/upload", () => ({ checkConflict: vi.fn() }));
vi.mock("@/utils/files/url.ts", () => ({ default: {} }));
vi.mock("@/notify", () => ({ notify: {} }));
vi.mock("@/notify/appNotifications", () => ({
  notifyMoveCopyComplete: vi.fn(),
  notifyOperationError: vi.fn(),
  notifyMoveCopyFailure: vi.fn(),
  extractMoveCopyErrorMessage: vi.fn(),
  formatNotificationCount: vi.fn(),
}));
vi.mock("@/notify/notificationActions", () => ({ goToItemNotificationButton: vi.fn() }));
vi.mock("@/components/ui/feedback/LoadingSpinner.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/files/listing/PathPickerButton.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/files/listing/ListingFilter.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/files/listing/FileList.vue", () => ({ default: { render: () => null } }));
import MoveCopy from "../MoveCopy.vue";

interface MoveCopyOptions {
  computed: {
    isShareContext(this: object): boolean;
    needsDestination(this: { destSource: string | null; isShareContext: boolean }): boolean;
  };
}

const { computed } = MoveCopy as MoveCopyOptions;

const needsDestination = (destSource: string | null): boolean =>
  computed.needsDestination.call({
    destSource,
    isShareContext: computed.isShareContext.call({}),
  });

describe("MoveCopy needs a destination", () => {
  beforeEach(() => {
    store.share = false;
    store.reqSource = "";
  });

  it("requires choosing a destination when the open request has no source (advanced search)", () => {
    expect(needsDestination(null)).toBe(true);
  });

  it("is satisfied once a destination source is chosen", () => {
    expect(needsDestination("data")).toBe(false);
  });

  it("does not require it in a normal listing, which has its own source", () => {
    store.reqSource = "data";
    expect(needsDestination(null)).toBe(false);
  });

  it("does not require it in a share", () => {
    store.share = true;
    expect(needsDestination(null)).toBe(false);
  });
});
