import { afterEach, beforeEach, describe, expect, it, type MockInstance, vi } from "vitest";
import { type App, createApp, h, reactive, type SetupContext } from "vue";
import {
  type FakeMediaSession,
  fakePlayers,
  installMediaSession,
  reapplyPlaybackRate,
  removeMediaSession,
  routeShowsMountedFile,
  settle,
  type Writable,
} from "@/composables/player/__tests__/mediaTestUtils.ts";
import { state } from "@/store/index.ts";
import VideoPlayer from "../VideoPlayer.vue";

const hoisted = vi.hoisted(() => ({
  /** Paths whose format needs transcoding first (the offer), and paths opened in an HLS mode by the URL. */
  needsTranscode: new Set<string>(),
  urlMode: new Map<string, string>(),
  videoPreviews: false,
  offerGate: null as null | Promise<void>,
  teardown: vi.fn(),
  dispose: vi.fn(),
  resetFileState: vi.fn(),
  initMode: vi.fn(),
  startTranscode: vi.fn(),
  attachStream: vi.fn(),
  acceptOffer: true,
  statusGate: null as null | Promise<void>,
  loadingCleanup: vi.fn(),
  enableLoading: vi.fn(),
}));

vi.mock("@/composables/player/useMediaPlayer.ts", () => import("@/composables/player/__tests__/mediaTestUtils.ts"));
vi.mock("@/i18n/index.ts", () => ({
  useI18n: () => ({ t: (key: string) => key, locale: { value: "en" } }),
  toStandardLocale: (id: string) => id,
}));
vi.mock("vue-router", () => ({ useRoute: () => ({ query: {}, path: "/files/src/a.mp4" }) }));
vi.mock("@/router/index.ts", () => ({
  router: { currentRoute: { value: { query: {}, path: "/files/src/a.mp4", hash: "" } }, replace: vi.fn() },
}));
vi.mock("@/store/index.ts", async () => {
  const { reactive: reactiveState } = await import("vue");
  return {
    state: reactiveState({
      route: { path: "/files/src/a.mp4" },
      sources: { current: "src" },
      navigation: { isTransitioning: false },
      playbackQueue: { queue: [], currentIndex: -1, loop: "off", shouldTogglePlayPause: false, isPlaying: false },
      mediaSettings: { enabled: true, profiles: [] },
      shareInfo: {},
    }),
    getters: {
      isMobile: () => false,
      isLoggedIn: () => true,
      isShare: () => false,
      previewPerms: () => ({ video: hoisted.videoPreviews }),
      sourcePermissions: () => ({ download: true }),
    },
    mutations: { setPlaybackState: vi.fn() },
  };
});
vi.mock("@/api/resources.js", () => ({ getPreviewURL: () => "/preview", getPreviewURLPublic: () => "/preview" }));
vi.mock("@/api/index.js", () => ({ resourcesApi: { getDownloadURL: () => "/download", getDownloadURLPublic: () => "/download" } }));
vi.mock("@/utils/config/constants.ts", () => ({ globalVars: { baseURL: "/", name: "FB", loginIcon: "/icon.png" } }));
vi.mock("@/utils/files/url.js", () => ({
  buildItemUrl: (source: string, path: string) => `/files/${source}${path}`,
  removeTrailingSlash: (path: string) => path.replace(/\/$/, ""),
}));
vi.mock("@/player/playback/playbackQueue.ts", () => ({
  formatArtist: (artist: string) => artist,
  getEndOfMediaAction: vi.fn(),
  getNextItem: vi.fn(),
  navigatePlaybackQueue: vi.fn(),
}));
vi.mock("@/player/ui/videoLoading.ts", () => ({ enableVideoLoadingIndicator: (...args: unknown[]) => {
    hoisted.enableLoading(...args);
    return hoisted.loadingCleanup;
  },
}));
vi.mock("@/components/files/preview/PreviewNotice.vue", () => ({
  default: { setup: (_props: object, { slots }: SetupContext) => () => h("div", { class: "offer-notice" }, slots.actions?.()) },
}));
vi.mock("@/components/ui/feedback/LoadingSpinner.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/files/player/controls/PlayerTimeSlider.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/files/player/controls/PlayerToast.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/files/player/controls/CaptionsOverlay.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/files/player/controls/PlayerSettingsMenu.vue", () => ({ default: { render: () => null } }));
vi.mock("@/components/files/player/skins/VideoSkin.vue", () => ({
  default: { setup: (_props: object, { slots }: SetupContext) => () => h("div", slots.default?.()) },
}));
vi.mock("@/composables/player/useNavChromePeek.ts", () => ({
  useNavChromePeek: () => ({ setupNavChromePeek: vi.fn(), teardownNavChromePeek: vi.fn() }),
  isControlOrMenuTarget: vi.fn(),
}));
vi.mock("@/composables/player/useSwipeNavigationGestures.ts", async () => {
  const { ref } = await import("vue");
  return {
    useSwipeNavigationGestures: () => ({
      speedToastVisible: ref(false),
      speedToastMessage: ref(""),
      resetEdgeGestureImmediate: vi.fn(),
      setupSwipeGestures: vi.fn(),
      teardownSwipeGestures: vi.fn(),
      clearDismissAnimTimers: vi.fn(),
    }),
  };
});
vi.mock("@/composables/player/useMediaKeyboard.ts", () => ({
  useMediaKeyboard: () => ({ attachKeyboard: vi.fn(), detachKeyboard: vi.fn() }),
}));
vi.mock("@/composables/player/usePlaybackQueue.ts", async () => {
  const { ref } = await import("vue");
  return {
    usePlaybackQueue: () => ({
      queueCount: ref(0),
      playbackQueue: ref([]),
      loop: ref("off"),
      playbackMode: ref("single"),
      setPlaybackMode: vi.fn(),
      setLoop: vi.fn(),
      toastVisible: ref(false),
      toastType: ref("mode"),
      toastIcon: ref(""),
      playbackModeMessage: ref(""),
      showQueuePrompt: vi.fn(),
      toggleSingleLoop: vi.fn(),
      cyclePlaybackModes: vi.fn(),
      playbackMenuInitialized: ref(false),
      loopMenuInitialized: ref(false),
      applyPlaybackMenu: vi.fn(),
      applyLoopMenu: vi.fn(),
      resetPlaybackMenuState: vi.fn(),
    }),
  };
});
/** A small stand-in for the transcode logic: the swap orchestration is what is under test here. */
vi.mock("@/composables/player/useTranscodePlayback.ts", async () => {
  const { computed, ref } = await import("vue");
  return {
    useTranscodePlayback: (opts: {
      shouldAutoplay: { value: boolean };
      getReq: () => { path: string };
      getRaw: () => string;
      onOfferShown: () => void;
    }) => {
      const transcodeOffer = ref<{ mode: string; sessions: never[] } | null>(null);
      const startRequested = ref(false);
      const transcodeMode = ref("native");
      const videoStreamAttached = ref(false);
      const lockedNativeVideoSrc = ref<string | null>(null);
      let offerId = 0;
      const offerTranscodePlayback = async () => {
        const id = ++offerId;
        await hoisted.offerGate;
        if (id !== offerId) return;
        transcodeOffer.value = { mode: "offer", sessions: [] };
        opts.onOfferShown();
      };
      const needs = () => hoisted.needsTranscode.has(opts.getReq().path);
      const isTranscodePlaybackMode = computed(() => transcodeMode.value !== "native");
      const shouldAttachVideoStream = computed(
        () => !needs() && (videoStreamAttached.value || opts.shouldAutoplay.value),
      );
      return {
        transcodeMode,
        transcodeSwitchInProgress: ref(false),
        transcodeOffer,
        transcodePlayback: ref(null),
        startRequested,
        lockedNativeVideoSrc,
        transcodeEnabled: ref(true),
        transcodeActive: ref(false),
        transcodeStartInProgress: ref(false),
        isTranscodePlaybackMode,
        wantsTranscodePlayback: isTranscodePlaybackMode,
        formatNeedsTranscode: computed(needs),
        shouldProactivelyOfferTranscode: computed(
          () => !startRequested.value && !isTranscodePlaybackMode.value && needs(),
        ),
        shouldAttachVideoStream,
        nativeVideoSrc: computed(() =>
          isTranscodePlaybackMode.value || needs() || !shouldAttachVideoStream.value ? null : opts.getRaw(),
        ),
        videoElementAutoplay: ref(false),
        videoStreamAttached,
        resetFileState: () => {
          hoisted.resetFileState();
          offerId++;
          videoStreamAttached.value = false;
          lockedNativeVideoSrc.value = null;
        },
        initTranscodeModeFromRoute: () => {
          hoisted.initMode();
          transcodeMode.value = hoisted.urlMode.get(opts.getReq().path) ?? "native";
        },
        ensureTranscodePlaybackController: vi.fn(),
        offerTranscodePlayback,
        startTranscodePlayback: hoisted.startTranscode,
        switchTranscodeMode: vi.fn(),
        teardownTranscodePlayback: hoisted.teardown,
        disposeTranscodeController: hoisted.dispose,
        attachVideoStreamAndPlay: hoisted.attachStream,
        clearAttachVideoStreamWait: vi.fn(),
        cancelNativeAttach: vi.fn(),
        disarmResumeOnNextGesture: vi.fn(),
        startVideoTranscode: async (isCurrent: () => boolean) => {
          await hoisted.statusGate;
          if (!isCurrent() || !hoisted.acceptOffer) return false;
          transcodeOffer.value = null;
          startRequested.value = true;
          return true;
        },
        onVideoLoadedMetadata: vi.fn(),
        onVideoPlaybackError: () => void offerTranscodePlayback(),
      };
    },
  };
});

const SUB = (name: string) => ({ name: `${name}.srt`, embedded: false, srclang: "en" });
const file = (name: string, extra: Partial<Props> = {}): Props => ({
  fileKey: `|src|/${name}.mp4`,
  raw: `/raw/${name}.mp4`,
  req: { name: `${name}.mp4`, type: "video/mp4", source: "src", path: `/${name}.mp4`, metadata: { title: name } },
  ...extra,
});
const withSubtitles = (name: string, ...subs: ReturnType<typeof SUB>[]): Props => {
  const base = file(name);
  return { ...base, req: { ...base.req, subtitles: subs } };
};
const FILE_A = file("a");
const FILE_B = file("b");
const FILE_C = file("c");

type Props = InstanceType<typeof VideoPlayer>["$props"];

describe("VideoPlayer file swap", () => {
  let app: App;
  let container: HTMLElement;
  let props: Writable<Props>;
  let unmounted = false;
  let session: FakeMediaSession;

  async function mountPlayer(initial: Partial<Props> = {}) {
    props = reactive({ ...FILE_A, autoPlayEnabled: false, ...initial });
    container = document.createElement("div");
    document.body.appendChild(container);
    app = createApp({ render: () => h(VideoPlayer, props) });
    app.mount(container);
    await settle();
  }

  async function swapTo(next: Partial<Props>) {
    Object.assign(props, next);
    await settle();
  }

  const video = () => container.querySelector("video") as HTMLVideoElement;

  beforeEach(() => {
    fakePlayers.length = 0;
    hoisted.needsTranscode.clear();
    hoisted.urlMode.clear();
    hoisted.offerGate = null;
    hoisted.acceptOffer = true;
    hoisted.statusGate = null;
    hoisted.videoPreviews = false;
    unmounted = false;
    vi.clearAllMocks();
    session = installMediaSession();
    vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(function (this: HTMLMediaElement) {
      this.playbackRate = this.defaultPlaybackRate;
    });
    vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
  });

  afterEach(() => {
    if (!unmounted) app.unmount();
    container.remove();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    removeMediaSession();
  });

  describe("native to native", () => {
    it("keeps the player instance and the element, and swaps src and the media session metadata", async () => {
      await mountPlayer({ autoPlayEnabled: true });
      const element = video();
      const handlers = session.setActionHandler.mock.calls.length;
      expect(fakePlayers).toHaveLength(1);
      expect(element.getAttribute("src")).toBe("/raw/a.mp4");

      await swapTo(FILE_B);

      expect(fakePlayers).toHaveLength(1);
      expect(fakePlayers[0]?.destroy).not.toHaveBeenCalled();
      expect(video()).toBe(element);
      expect(element.getAttribute("src")).toBe("/raw/b.mp4");
      expect(session.metadata).toMatchObject({ title: "b" });
      expect(session.setActionHandler).toHaveBeenCalledTimes(handlers);
      expect(reapplyPlaybackRate).toHaveBeenCalled();
    });

    it("attaches the stream on the first play of a file that was not set to autoplay", async () => {
      await mountPlayer({ autoPlayEnabled: false });
      expect(video().getAttribute("src")).toBeNull();

      video().dispatchEvent(new Event("play"));

      expect(fakePlayers[0]?.pause).toHaveBeenCalled();
      expect(hoisted.attachStream).toHaveBeenCalledTimes(1);
    });

    it("sets up the loading indicator again for each file", async () => {
      await mountPlayer();
      expect(hoisted.enableLoading).toHaveBeenCalledTimes(1);

      await swapTo(FILE_B);
      expect(hoisted.loadingCleanup).toHaveBeenCalledTimes(1);
      expect(hoisted.enableLoading).toHaveBeenCalledTimes(2);

      await swapTo(FILE_C);
      expect(hoisted.loadingCleanup).toHaveBeenCalledTimes(2);
      expect(hoisted.enableLoading).toHaveBeenCalledTimes(3);
    });

    it("shows the offer without destroying the player, and the next file swaps normally", async () => {
      await mountPlayer({ autoPlayEnabled: true });
      const element = video();
      hoisted.needsTranscode.add("/b.mp4");
      hoisted.teardown.mockClear();
      await swapTo(FILE_B);

      expect(container.querySelector(".offer-notice")).not.toBeNull();
      expect(container.querySelector<HTMLElement>(".video-player-container")?.style.display).toBe("none");
      expect(fakePlayers[0]?.destroy).not.toHaveBeenCalled();
      expect(video()).toBe(element);
      expect(element.getAttribute("src")).toBeNull();
      expect(hoisted.teardown).toHaveBeenCalledWith({ stopSession: true });
      // a play while the offer shows (keys, media session) is paused again, and no stream is attached
      element.dispatchEvent(new Event("play"));
      expect(fakePlayers[0]?.pause).toHaveBeenCalled();
      expect(hoisted.attachStream).not.toHaveBeenCalled();

      await swapTo(FILE_C);

      expect(container.querySelector(".offer-notice")).toBeNull();
      expect(container.querySelector<HTMLElement>(".video-player-container")?.style.display).toBe("");
      expect(fakePlayers).toHaveLength(1);
      expect(video()).toBe(element);
      expect(element.getAttribute("src")).toBe("/raw/c.mp4");
    });

    it("starts HLS on the same instance when the offer is accepted", async () => {
      await mountPlayer({ autoPlayEnabled: true });
      hoisted.needsTranscode.add("/b.mp4");
      await swapTo(FILE_B);
      hoisted.startTranscode.mockClear();
      hoisted.resetFileState.mockClear();

      container.querySelector<HTMLButtonElement>(".offer-notice button")?.click();
      await settle();

      expect(hoisted.resetFileState).toHaveBeenCalled();
      expect(hoisted.startTranscode).toHaveBeenCalledWith({ autoplay: true });
      expect(fakePlayers).toHaveLength(1);
      expect(fakePlayers[0]?.destroy).not.toHaveBeenCalled();
      expect(container.querySelector(".offer-notice")).toBeNull();
    });

    it("does not start a file the route left while the status request was pending", async () => {
      hoisted.needsTranscode.add("/a.mp4");
      let release = () => {};
      hoisted.statusGate = new Promise<void>((resolve) => {
        release = resolve;
      });
      await mountPlayer();
      container.querySelector<HTMLButtonElement>(".offer-notice button")?.click();
      routeShowsMountedFile.mockReturnValueOnce(false);
      release();
      await settle();
      expect(hoisted.startTranscode).not.toHaveBeenCalled();
    });

    it("keeps the offer when it cannot be accepted", async () => {
      await mountPlayer();
      hoisted.needsTranscode.add("/b.mp4");
      await swapTo(FILE_B);
      hoisted.acceptOffer = false;
      hoisted.startTranscode.mockClear();

      container.querySelector<HTMLButtonElement>(".offer-notice button")?.click();
      await settle();

      expect(hoisted.startTranscode).not.toHaveBeenCalled();
      expect(container.querySelector(".offer-notice")).not.toBeNull();
    });

    it("creates the player on accept when the offer came before the first mount", async () => {
      hoisted.needsTranscode.add("/a.mp4");
      await mountPlayer({ autoPlayEnabled: true });
      expect(container.querySelector(".offer-notice")).not.toBeNull();
      expect(fakePlayers).toHaveLength(0);

      container.querySelector<HTMLButtonElement>(".offer-notice button")?.click();
      await settle();

      expect(fakePlayers).toHaveLength(1);
      expect(hoisted.startTranscode).toHaveBeenCalledTimes(1);
      expect(container.querySelector(".offer-notice")).toBeNull();
    });

    it("starts the HLS session of the next file from the URL mode on the same instance", async () => {
      await mountPlayer();
      hoisted.urlMode.set("/b.mp4", "quality");
      await swapTo(FILE_B);
      expect(fakePlayers).toHaveLength(1);
      expect(hoisted.startTranscode).toHaveBeenCalledTimes(1);
      expect(video().getAttribute("src")).toBeNull();
    });
  });

  describe("rapid swaps", () => {
    it("drops the work of a file that was replaced while its offer lookup was pending", async () => {
      await mountPlayer({ autoPlayEnabled: true });
      let release!: () => void;
      hoisted.offerGate = new Promise<void>((resolve) => {
        release = resolve;
      });
      hoisted.needsTranscode.add("/b.mp4");
      await swapTo(FILE_B); // its offer lookup is still pending
      hoisted.offerGate = null;

      await swapTo(FILE_C);
      release();
      await settle();

      expect(container.querySelector(".offer-notice")).toBeNull();
      expect(fakePlayers).toHaveLength(1);
      expect(fakePlayers[0]?.destroy).not.toHaveBeenCalled();
      expect(video().getAttribute("src")).toBe("/raw/c.mp4");
    });

    it("mounts the new file when the swap arrives before the first player exists", async () => {
      let release!: () => void;
      hoisted.offerGate = new Promise<void>((resolve) => {
        release = resolve;
      });
      hoisted.needsTranscode.add("/a.mp4");
      await mountPlayer({ autoPlayEnabled: true });
      expect(fakePlayers).toHaveLength(0);
      hoisted.offerGate = null;

      await swapTo(FILE_B);
      expect(fakePlayers).toHaveLength(1);
      expect(video().getAttribute("src")).toBe("/raw/b.mp4");
      release();
      await settle();

      expect(container.querySelector(".offer-notice")).toBeNull();
      expect(fakePlayers).toHaveLength(1);
      expect(video().getAttribute("src")).toBe("/raw/b.mp4");
    });
  });

  describe("subtitles", () => {
    it("labels tracks by format, adding the scanned name only where format and language match", async () => {
      const track = (name: string, srclang: string) => ({ name, srclang, embedded: false });
      await mountPlayer(
        withSubtitles("a", track("a.en.srt", "en"), track("a.en.SRT", "en"), track("a.fr.srt", "fr"), track("a.en.vtt", "en")),
      );

      const labels = [...container.querySelectorAll("track")].map((t) => t.getAttribute("label"));
      expect(labels).toEqual([".en.srt", ".en.SRT", ".srt", ".vtt"]);
    });

    it("adds and removes the tracks with the file", async () => {
      await mountPlayer();
      expect(container.querySelectorAll("track")).toHaveLength(0);

      await swapTo(withSubtitles("b", SUB("b1"), SUB("b2")));
      expect([...container.querySelectorAll("track")].map((t) => t.dataset.subtitleName)).toEqual(["b1.srt", "b2.srt"]);
      expect(container.querySelector(".video-player-container")?.classList.contains("no-captions")).toBe(false);

      await swapTo(file("c"));
      expect(container.querySelectorAll("track")).toHaveLength(0);
      expect(container.querySelector(".video-player-container")?.classList.contains("no-captions")).toBe(true);
      expect(fakePlayers).toHaveLength(1);
    });

    it("replaces the track elements instead of patching them", async () => {
      await mountPlayer(withSubtitles("a", SUB("a1")));
      const first = container.querySelector("track");

      await swapTo(withSubtitles("b", SUB("b1")));

      const second = container.querySelector("track");
      expect(second).not.toBe(first);
      expect(second?.dataset.subtitleName).toBe("b1.srt");
      expect(container.contains(first)).toBe(false);
    });
  });

  describe("artwork", () => {
    afterEach(() => {
      Object.assign(state, { user: undefined });
    });
    it.each([
      [".mp4", false],
      [".mkv .MP4", false],
      [".mp4x", true],
    ])("with previews disabled for %s, shows the poster: %s", async (disablePreviewExt, shown) => {
      hoisted.videoPreviews = true;
      Object.assign(state, { user: { disablePreviewExt } });
      const base = file("a");
      await mountPlayer({ req: { ...base.req, hasPreview: true } });
      expect(video().hasAttribute("poster")).toBe(shown);
    });
  });

  it("destroys the instance only on unmount", async () => {
    await mountPlayer();
    await swapTo(FILE_B);
    expect(fakePlayers[0]?.destroy).not.toHaveBeenCalled();
    app.unmount();
    unmounted = true;
    expect(fakePlayers[0]?.destroy).toHaveBeenCalledTimes(1);
    expect(hoisted.dispose).toHaveBeenCalledWith({ stopSession: true });
  });

  describe("leaks", () => {
    const pagehideCalls = (spy: MockInstance<Window["addEventListener"]>) =>
      spy.mock.calls.filter(([type]) => type === "pagehide");

    it("registers the page listeners once, however many files are swapped, and removes them on unmount", async () => {
      const add = vi.spyOn(window, "addEventListener");
      const remove = vi.spyOn(window, "removeEventListener");
      await mountPlayer();
      for (const next of [FILE_B, FILE_C, FILE_B]) await swapTo(next);
      expect(pagehideCalls(add)).toHaveLength(1);
      expect(pagehideCalls(remove)).toHaveLength(0);

      app.unmount();
      unmounted = true;
      expect(pagehideCalls(remove)).toHaveLength(1);
    });
  });
});
