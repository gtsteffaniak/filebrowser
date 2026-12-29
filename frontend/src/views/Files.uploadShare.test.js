import { beforeEach, describe, expect, it, vi } from "vitest";

const { state, route, mutations, resourcesApi } = vi.hoisted(() => {
  const mockState = {};
  return {
    state: mockState,
    route: { hash: "" },
    mutations: {
      setShareInfo: vi.fn((info) => {
        mockState.shareInfo = { ...mockState.shareInfo, ...info };
      }),
      setShareData: vi.fn((data) => Object.assign(mockState.shareInfo, data)),
      setReload: vi.fn((value) => {
        mockState.reload = value;
      }),
      setLoading: vi.fn(),
      replaceRequest: vi.fn(),
    },
    resourcesApi: { fetchFilesPublic: vi.fn() },
  };
});
vi.mock("@/store/index.ts", () => ({
  state,
  mutations,
  getters: { shareHash: () => route.hash, routePath: () => `/${route.hash}` },
}));
vi.mock("@/api/index.js", () => ({
  resourcesApi,
  shareApi: { getShareInfoPublic: async () => ({ shareType: "upload", hasPassword: true }) },
  mediaApi: {},
}));
vi.mock("@/router/index.ts", () => ({ router: {} }));
vi.mock("@/utils/asyncComponent.js", () => ({ createAsyncComponent: () => ({}) }));
vi.mock("@/utils/cache/listingCache.ts", () => ({ clearListingCache: vi.fn() }));
vi.mock("@/utils/cache/metadataCache.ts", () => ({ invalidateDirMetadataCache: vi.fn() }));
vi.mock("@/utils/cache/imageCache.ts", () => ({ clearImageCache: vi.fn() }));
vi.mock("@/utils/download.js", () => ({ showShareDownloadPrompt: vi.fn() }));
vi.mock("@/utils/listing/selectAndScroll.ts", () => ({ selectAndScrollToIndex: vi.fn() }));
vi.mock("@/views/Errors.vue", () => ({ default: { render: () => null } }));
vi.mock("@/views/files/Preview.vue", () => ({ default: { render: () => null } }));
vi.mock("@/views/files/ListingView.vue", () => ({ default: { render: () => null } }));
import Files from "./Files.vue";

const { fetchData } = Files.methods;

// Upload shares can't be browsed, so the server answers an accepted password with 404.
function answerPasswordCheck(status) {
  let passwordValidMeanwhile;
  resourcesApi.fetchFilesPublic.mockImplementation(async () => {
    passwordValidMeanwhile = state.shareInfo.passwordValid;
    throw Object.assign(new Error(), { status });
  });
  return () => passwordValidMeanwhile;
}

describe("Files on a password-protected upload share", () => {
  let page;

  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    route.hash = "abc123";
    Object.assign(state, {
      shareInfo: { hash: "", passwordValid: false },
      user: { sorting: {} },
      route: { path: "/public/share/abc123" },
      navigation: {},
      req: {},
      reload: false,
    });
    page = {
      fetchId: 0,
      lastShareHash: "",
      sharePassword: "secret",
      clearStoredSharePassword: vi.fn(),
      showPasswordPrompt: vi.fn(),
      highlightPending: vi.fn(),
    };
  });

  it("is locked until the password is accepted", async () => {
    const passwordValidMeanwhile = answerPasswordCheck(404);
    await fetchData.call(page);
    expect(passwordValidMeanwhile()).toBe(false);
    expect(state.shareInfo.passwordValid).toBe(true);
  });

  it("stays unlocked while the reload after an upload checks the password again", async () => {
    answerPasswordCheck(404);
    await fetchData.call(page);
    state.reload = true;
    const passwordValidMeanwhile = answerPasswordCheck(404);
    await fetchData.call(page);
    expect(passwordValidMeanwhile()).toBe(true);
    expect(state.shareInfo.passwordValid).toBe(true);
  });

  it("is locked again if a reload finds that the password no longer works", async () => {
    answerPasswordCheck(404);
    await fetchData.call(page);
    state.reload = true;
    answerPasswordCheck(401);
    await fetchData.call(page);
    expect(state.shareInfo.passwordValid).toBe(false);
    expect(page.showPasswordPrompt).toHaveBeenCalled();
  });

  it("doesn't pass its unlocked state to another share opened during a reload", async () => {
    answerPasswordCheck(404);
    await fetchData.call(page);
    state.reload = true;
    const reload = fetchData.call(page);
    route.hash = "def456";
    localStorage.setItem("sharepass:def456", "other");
    const passwordValidMeanwhile = answerPasswordCheck(404);
    await Promise.all([reload, fetchData.call(page)]);
    expect(resourcesApi.fetchFilesPublic).toHaveBeenLastCalledWith(
      "/", "def456", "other", false, false, false, expect.anything(),
    );
    expect(passwordValidMeanwhile()).toBe(false);
    expect(state.shareInfo.passwordValid).toBe(true);
  });

  it("doesn't pass its unlocked state to another share that asks for its password", async () => {
    answerPasswordCheck(404);
    await fetchData.call(page);
    route.hash = "def456";
    await fetchData.call(page);
    expect(page.showPasswordPrompt).toHaveBeenCalled();
    expect(state.shareInfo.passwordValid).toBe(false);
  });
});
