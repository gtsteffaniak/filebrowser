import { beforeEach, describe, expect, it, type Mock, vi } from "vitest";
import { nextTick, shallowRef } from "vue";
import { mutations, state } from "@/store/index.ts";
import { type PlaybackStore, useMediaPlayer } from "../useMediaPlayer.ts";
import { withSetup } from "./mediaTestUtils.ts";

const hoisted = vi.hoisted(() => ({
  state: {
    route: { path: "/files/src/a.mp4", name: "Files" },
    sources: { current: "src" },
    playbackQueue: { queue: [], currentIndex: -1, loop: "off", shouldTogglePlayPause: false },
  },
}));

vi.mock("@/i18n/index.ts", () => ({ useI18n: () => ({ t: (key: string) => key }) }));
vi.mock("@/router/index.ts", () => ({ router: { currentRoute: { value: { query: {}, path: "", hash: "" } }, replace: vi.fn() } }));
vi.mock("@/store/index.ts", async () => {
  const { reactive } = await import("vue");
  return { state: reactive(hoisted.state), mutations: { setPlaybackState: vi.fn() } };
});
vi.mock("@/utils/config/constants.ts", () => ({ globalVars: { baseURL: "/" } }));
vi.mock("@/player/playback/playbackQueue.ts", () => ({ getEndOfMediaAction: vi.fn(), navigatePlaybackQueue: vi.fn() }));
vi.mock("@/utils/files/url.js", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils/files/url.js")>()),
  buildItemUrl: (source: string, path: string) => `/files/${source}${path}`,
  removeTrailingSlash: (path: string) => path.replace(/\/$/, ""),
}));

function makeMedia(): HTMLMediaElement {
  const media = document.createElement("video");
  media.load = vi.fn(() => {
    media.playbackRate = media.defaultPlaybackRate;
  });
  media.pause = vi.fn();
  return media;
}

function setup(kind: "audio" | "video" = "video") {
  const media = makeMedia();
  media.setAttribute("src", "blob:a");
  const store = {
    target: media,
    destroy: vi.fn(),
    setPlaybackRate: vi.fn(),
  } as unknown as PlaybackStore & { destroy: Mock };
  const player = shallowRef<PlaybackStore | null>(store);
  const hooks = { destroy: vi.fn(), beforeStopMedia: vi.fn(), onReleaseFile: vi.fn(), restoreSource: vi.fn() };
  const { result } = withSetup(() =>
    useMediaPlayer({
      kind,
      player,
      getPlayerElement: () => ({ store }),
      getMediaElement: () => media,
      getRequestedFile: () => ({ source: "src", path: "/a.mp4" }),
      onPlaybackState: vi.fn(),
      ...hooks,
    }),
  );
  result.setMountedFile("src", "/a.mp4");
  return { media, store, player, hooks, ...result };
}

async function navigateTo(path: string, name = "Files") {
  state.route.path = path;
  state.route.name = name;
  await nextTick();
}

describe(useMediaPlayer, () => {
  beforeEach(() => {
    vi.clearAllMocks();
    state.route.path = "/files/src/a.mp4";
    state.route.name = "Files";
  });

  describe("releaseFile", () => {
    it("stops the media but keeps the instance", () => {
      const { releaseFile, media, store, player, hooks } = setup();
      releaseFile();
      expect(hooks.beforeStopMedia).toHaveBeenCalledTimes(1);
      expect(media.pause).toHaveBeenCalled();
      expect(media.hasAttribute("src")).toBe(false);
      expect(media.load).toHaveBeenCalled();
      expect(hooks.onReleaseFile).toHaveBeenCalledTimes(1);
      expect(player.value).toBe(store);
      expect(store.destroy).not.toHaveBeenCalled();
      expect(hooks.destroy).not.toHaveBeenCalled();
    });

    it("keeps the playback rate across the load, also when released twice", () => {
      const { releaseFile, reapplyPlaybackRate, media, store } = setup();
      media.playbackRate = 1.5;
      releaseFile();
      releaseFile();
      expect(media.playbackRate).toBe(1.5);
      media.playbackRate = 1;
      reapplyPlaybackRate();
      expect(store.setPlaybackRate).toHaveBeenCalledWith(1.5);
    });

    it("reports that playback stopped, because load() drops the pause event", () => {
      const { releaseFile } = setup();
      releaseFile();
      expect(mutations.setPlaybackState).toHaveBeenCalledWith(false);
    });
  });

  describe("route leave", () => {
    it("releases the file instead of destroying", async () => {
      const { hooks, media, store } = setup();
      await navigateTo("/files/src/");
      expect(hooks.destroy).not.toHaveBeenCalled();
      expect(hooks.onReleaseFile).toHaveBeenCalledTimes(1);
      expect(media.hasAttribute("src")).toBe(false);
      expect(store.destroy).not.toHaveBeenCalled();
    });

    it("does nothing while the route still matches the file", async () => {
      const { hooks } = setup();
      await navigateTo("/files/src/a.mp4/");
      await navigateTo("/files/src/a.mp4#t=1");
      expect(hooks.onReleaseFile).not.toHaveBeenCalled();
      expect(hooks.destroy).not.toHaveBeenCalled();
    });

    it("treats an encoded reserved character as the same file", async () => {
      const { hooks, setMountedFile } = setup();
      setMountedFile("src", "/a,b.mp4");
      await navigateTo("/files/src/a%2Cb.mp4");
      expect(hooks.onReleaseFile).not.toHaveBeenCalled();
    });

    it("does not treat an encoded # in a filename as a fragment", async () => {
      const { hooks } = setup();
      await navigateTo("/files/src/a.mp4%23extra.mp4");
      expect(hooks.onReleaseFile).toHaveBeenCalledTimes(1);
    });

    it("keeps an encoded slash in a source name apart from the file path", async () => {
      const { hooks, setMountedFile } = setup();
      setMountedFile("a", "/b/c.mp4");
      await navigateTo("/files/a%2Fb/c.mp4");
      expect(hooks.onReleaseFile).toHaveBeenCalledTimes(1);
    });

    it("releases on a non-file route that parses to the mounted source and path", async () => {
      const { hooks, setMountedFile } = setup();
      setMountedFile("settings", "/src/a.mp4");
      await navigateTo("/settings/src/a.mp4", "Settings");
      expect(hooks.onReleaseFile).toHaveBeenCalledTimes(1);
    });

    it("releases only once per mounted file", async () => {
      const { hooks, setMountedFile } = setup();
      await navigateTo("/files/src/");
      await navigateTo("/files/src/b.mp4");
      expect(hooks.onReleaseFile).toHaveBeenCalledTimes(1);
      setMountedFile("src", "/b.mp4");
      await navigateTo("/files/src/c.mp4");
      expect(hooks.onReleaseFile).toHaveBeenCalledTimes(2);
    });

    it("still destroys when there is no file path", () => {
      const media = makeMedia();
      const destroy = vi.fn();
      const { result } = withSetup(() =>
        useMediaPlayer({
          kind: "video",
          player: shallowRef<PlaybackStore | null>(null),
          getPlayerElement: () => null,
          getMediaElement: () => media,
          getRequestedFile: () => null,
          onPlaybackState: vi.fn(),
          destroy,
        }),
      );
      result.stopIfRouteLeftThisFile();
      expect(destroy).toHaveBeenCalledTimes(1);
    });

    it("does nothing after the final teardown", async () => {
      const { hooks, lifecycle } = setup();
      lifecycle.tornDown = true;
      await navigateTo("/files/src/");
      expect(hooks.onReleaseFile).not.toHaveBeenCalled();
    });
  });
});
