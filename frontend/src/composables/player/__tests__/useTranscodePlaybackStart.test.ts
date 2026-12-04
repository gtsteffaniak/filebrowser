import type { PlaybackStore } from "../useMediaPlayer.ts";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { nextTick, reactive, ref, shallowRef } from "vue";
import { getTranscodeSessions } from "@/api/transcode.ts";
import { router } from "@/router/index.ts";
import { useTranscodePlayback } from "../useTranscodePlayback.ts";
import { transcodeStatus, withSetup } from "./mediaTestUtils.ts";

const hoisted = vi.hoisted(() => ({
  needsTranscode: { value: false },
  results: [] as Array<{ ok: boolean; reason?: string }>,
  starts: [] as Array<Record<string, (...args: unknown[]) => unknown>>,
  gate: null as Promise<void> | null,
}));

vi.mock("@/api/transcode.ts", () => ({ getTranscodeSessions: vi.fn() }));
vi.mock("@/api/viewToken.js", () => ({ getCachedViewToken: () => "" }));
vi.mock("@/i18n/index.ts", () => ({ useI18n: () => ({ t: (key: string) => key }) }));
vi.mock("@/notify/index.ts", () => ({ notify: { showError: vi.fn() } }));
vi.mock("@/router/index.ts", () => ({
  router: { currentRoute: { value: { query: {}, path: "/files/a.mp4", hash: "" } }, replace: vi.fn() },
}));
vi.mock("@/store/index.ts", () => ({
  state: { mediaSettings: { enabled: true, profiles: [] } },
  getters: { isShare: () => false, isLoggedIn: () => true },
  mutations: { setPlaybackState: vi.fn() },
}));
vi.mock("@/player/transcoding/canBrowserPlayNative.ts", () => ({ needsTranscodeFirst: () => hoisted.needsTranscode.value }));
vi.mock("@/player/transcoding/transcodeMode.ts", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/player/transcoding/transcodeMode.ts")>()),
  isTranscodeAvailable: () => true,
}));
vi.mock("@/player/transcoding/transcodePlaybackController.ts", () => ({
  TranscodePlaybackController: class {
    disposed = false;
    active = false;
    startInProgress = false;
    sessionController = null;
    start = vi.fn(async (params: Record<string, (...args: unknown[]) => unknown>) => {
      hoisted.starts.push(params);
      await hoisted.gate;
      return hoisted.results.shift() ?? { ok: true };
    });
    teardownLocal = vi.fn();
    dispose = vi.fn(() => {
      this.disposed = true;
    });
  },
}));

const getSessions = vi.mocked(getTranscodeSessions);
const replace = vi.mocked(router.replace);

const REQ = { source: "src", path: "/a.mp4", name: "a.mp4", type: "video/mp4", viewToken: "token" };

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

function setup({
  query = {},
  player = null,
  video = null,
  route,
}: { query?: Record<string, string>; player?: unknown; video?: HTMLVideoElement | null; route?: { query: Record<string, string>; path: string; hash: string } } = {}) {
  const hooks = { onOfferShown: vi.fn(), onPlaybackStart: vi.fn() };
  const { result } = withSetup(() =>
    useTranscodePlayback({
      player: shallowRef(player as PlaybackStore | null),
      shouldAutoplay: ref<boolean>(false),
      getReq: () => REQ,
      getRaw: () => "/raw/a.mp4",
      getRoute: () => (route ?? { query, path: "/files/a.mp4", hash: "" }) as never,
      getVideoElement: () => video,
      getPlaybackMedia: () => video,
      getContainerElement: () => null,
      isTornDown: () => false,
      isPlaybackLoading: () => false,
      onStreamAttach: vi.fn(),
      ...hooks,
    }),
  );
  return { transcode: result, hooks };
}

describe("useTranscodePlayback start and offer ownership", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    hoisted.needsTranscode.value = false;
    hoisted.results = [];
    hoisted.starts = [];
    hoisted.gate = null;
  });

  describe("offer after a confirmed playback failure", () => {
    it("offers even when the probe predicts native support, but only for a confirmed failure", async () => {
      getSessions.mockResolvedValue(transcodeStatus({ enabled: true, canStart: true, sessions: [] }));
      const proactive = setup();
      await proactive.transcode.offerTranscodePlayback();
      expect(proactive.transcode.transcodeOffer.value).toBeNull();

      const confirmed = setup();
      await confirmed.transcode.offerTranscodePlayback({ confirmedFailure: true });
      expect(confirmed.transcode.transcodeOffer.value?.mode).toBe("offer");
    });
  });

  describe("obsolete offer lookups ", () => {
    it("does not publish an offer when the file was reset while the lookup was pending", async () => {
      hoisted.needsTranscode.value = true;
      const lookup = deferred<unknown>();
      getSessions.mockReturnValue(lookup.promise as never);
      const { transcode, hooks } = setup();
      const pending = transcode.offerTranscodePlayback();
      transcode.resetFileState();
      lookup.resolve(transcodeStatus({ enabled: true, canStart: true, sessions: [] }));
      await pending;
      expect(transcode.transcodeOffer.value).toBeNull();
      expect(hooks.onOfferShown).not.toHaveBeenCalled();
    });

    it("does not publish an offer after the lookup failed for an obsolete request", async () => {
      hoisted.needsTranscode.value = true;
      const lookup = deferred<unknown>();
      getSessions.mockReturnValue(lookup.promise as never);
      const { transcode, hooks } = setup();
      const pending = transcode.offerTranscodePlayback();
      transcode.teardownTranscodePlayback({ stopSession: true });
      lookup.resolve(Promise.reject(new Error("503")));
      await pending;
      expect(hooks.onOfferShown).not.toHaveBeenCalled();
    });
  });

  describe("start preparation", () => {
    it("drops a start whose session lookup finishes after teardown", async () => {
      const lookup = deferred<unknown>();
      getSessions.mockReturnValue(lookup.promise as never);
      const { transcode } = setup();
      const pending = transcode.startTranscodePlayback({ mode: "balanced" });
      transcode.teardownTranscodePlayback({ stopSession: true });
      lookup.resolve(transcodeStatus({ canStart: false, sessions: [] }));
      const result = await pending;
      expect(result).toEqual({ ok: false, reason: "cancelled" });
      expect(hoisted.starts).toHaveLength(0);
      expect(transcode.transcodeMode.value).toBe("native");
      expect(transcode.transcodeSwitchInProgress.value).toBe(false);
    });
  });

  describe("recovery result", () => {
    async function recoverWith(second: { ok: boolean; reason?: string }) {
      const { transcode } = setup();
      hoisted.results = [{ ok: true }, second];
      await transcode.startTranscodePlayback({ mode: "balanced", replaceSessionId: "s1" });
      const recover = hoisted.starts[0]?.onRecoverPlayback;
      if (!recover) throw new Error("no recover callback");
      return (await recover({ startSec: 5, sessionId: "s1", mode: "balanced" })) as boolean;
    }

    it("reports recovery only when the replacement attachment succeeded", async () => {
      expect(await recoverWith({ ok: true })).toBe(true);
      expect(await recoverWith({ ok: false, reason: "fallback" })).toBe(false);
      expect(await recoverWith({ ok: false, reason: "error" })).toBe(false);
    });

    it("does not report a superseded or torn-down replacement as a failure", async () => {
      expect(await recoverWith({ ok: false, reason: "cancelled" })).toBe(true);
      expect(await recoverWith({ ok: false, reason: "recovered" })).toBe(true);
    });
  });

  describe("terminal attachment failure", () => {
    it("restores native mode for a natively playable source", async () => {
      hoisted.results = [{ ok: false, reason: "fallback" }];
      const { transcode } = setup();
      const result = await transcode.startTranscodePlayback({ mode: "balanced" });
      expect(result).toEqual({ ok: false, reason: "fallback" });
      expect(transcode.transcodeMode.value).toBe("native");
    });

    it("offers transcoding again when native playback is not possible either", async () => {
      hoisted.needsTranscode.value = true;
      getSessions.mockResolvedValue(transcodeStatus({ enabled: true, canStart: true, sessions: [] }));
      hoisted.results = [{ ok: false, reason: "fallback" }];
      const { transcode, hooks } = setup();
      await transcode.startTranscodePlayback({ mode: "balanced" });
      expect(transcode.transcodeMode.value).toBe("native");
      expect(transcode.transcodeOffer.value?.mode).toBe("offer");
      expect(hooks.onOfferShown).toHaveBeenCalledTimes(1);
    });
  });

  describe("route change during a standalone start", () => {
    async function runStartWithRouteChanges(routeModes: string[]) {
      getSessions.mockResolvedValue(transcodeStatus({ canStart: false, sessions: [] }));
      const route = reactive({ query: {} as Record<string, string>, path: "/files/a.mp4", hash: "" });
      replace.mockImplementation((async (to: { query: Record<string, string> }) => {
        await new Promise<void>((resolve) => {
          setTimeout(resolve, 0);
        });
        route.query = to.query;
      }) as never);
      const gate = deferred<void>();
      hoisted.gate = gate.promise;
      const { transcode } = setup({ route });
      const pending = transcode.startTranscodePlayback({ mode: "quality" });
      await vi.waitFor(() => expect(hoisted.starts).toHaveLength(1));

      for (const mode of routeModes) {
        route.query = { transcode: mode };
        await nextTick();
      }
      hoisted.gate = null;
      gate.resolve();
      await pending;
      await vi.waitFor(() => expect(transcode.transcodeSwitchInProgress.value).toBe(false));
      await new Promise<void>((resolve) => {
        setTimeout(resolve, 20);
      });
      return { transcode, route };
    }

    it("ends on the newer mode in the state and the URL once the route settles", async () => {
      const { transcode, route } = await runStartWithRouteChanges(["balanced"]);

      expect(hoisted.starts.map((start) => start.mode)).toEqual(["quality", "balanced"]);
      expect(transcode.transcodeMode.value).toBe("balanced");
      expect(route.query.transcode).toBe("balanced");
    });

    it("keeps the start mode when the route returns to it before the start finishes", async () => {
      const { transcode, route } = await runStartWithRouteChanges(["balanced", "quality"]);

      expect(hoisted.starts.map((start) => start.mode)).toEqual(["quality"]);
      expect(transcode.transcodeMode.value).toBe("quality");
      expect(route.query.transcode).toBe("quality");
    });
  });

  describe("playback URL after a managed switch", () => {
    it("writes the HLS mode to the URL after a successful start", async () => {
      hoisted.results = [{ ok: true }];
      const { transcode } = setup();
      await transcode.startTranscodePlayback({ mode: "balanced" });
      expect(replace).toHaveBeenCalledTimes(1);
      expect(replace.mock.calls[0]?.[0]).toMatchObject({ query: { transcode: "balanced" } });
    });

    it("removes the rejected HLS mode from the URL after a capacity fallback", async () => {
      hoisted.results = [{ ok: false, reason: "capacity" }];
      const { transcode } = setup({ query: { transcode: "balanced", keep: "1" } });
      await transcode.startTranscodePlayback({ mode: "balanced" });
      expect(transcode.transcodeMode.value).toBe("native");
      expect(replace).toHaveBeenCalled();
      expect(replace.mock.calls.at(-1)?.[0]).toHaveProperty("query", { keep: "1" });
    });
  });

  describe("pause at zero when switching to native", () => {
    it("does not start playback of a paused player at 0:00", async () => {
      const video = document.createElement("video");
      video.play = vi.fn(() => Promise.resolve());
      const player = { currentTime: 0, paused: true, target: document.createElement("video"), play: vi.fn(() => Promise.resolve()) };
      const { transcode } = setup({ query: { transcode: "balanced" }, player, video });
      transcode.initTranscodeModeFromRoute();
      expect(transcode.transcodeMode.value).toBe("balanced");
      await transcode.switchTranscodeMode("native");
      expect(video.play).not.toHaveBeenCalled();
      expect(player.play).not.toHaveBeenCalled();
    });
  });
});
