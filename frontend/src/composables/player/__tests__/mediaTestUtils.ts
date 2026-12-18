import type { TranscodeSession, TranscodeStatus } from "@/types/transcode.ts";
import { type Mock, vi } from "vitest";
import { type App, createApp, defineComponent, h, nextTick } from "vue";
import type { PlaybackStore, useMediaPlayer as realUseMediaPlayer } from "../useMediaPlayer.ts";

// --- Shared helpers for player tests ---

/** Lets the pending awaits, timers and renders of a swap finish. */
export async function settle(): Promise<void> {
  for (let i = 0; i < 5; i++) {
    await nextTick();
    await new Promise<void>((resolve) => {
      setTimeout(resolve, 0);
    });
  }
}

export interface FakeMediaSession {
  metadata: Partial<MediaMetadataInit> | null;
  setActionHandler: Mock;
  playbackState: string;
}

/** Replaces `navigator.mediaSession`; undo it with `removeMediaSession` (and `vi.unstubAllGlobals`). */
export function installMediaSession(): FakeMediaSession {
  const session: FakeMediaSession = { metadata: null, setActionHandler: vi.fn(), playbackState: "none" };
  vi.stubGlobal(
    "MediaMetadata",
    class FakeMetadata {
      constructor(init: MediaMetadataInit) {
        Object.assign(this, init);
      }
    },
  );
  Object.defineProperty(navigator, "mediaSession", { value: session, configurable: true });
  return session;
}

export function removeMediaSession(): void {
  Reflect.deleteProperty(navigator, "mediaSession");
}

/** Component props without the readonly flag, so a test can change them like a parent would. */
export type Writable<T> = { -readonly [K in keyof T]: T[K] };

type Options = Parameters<typeof realUseMediaPlayer>[0];
type Handlers = { play?: () => void; pause?: () => void; timeupdate?: () => void };

export class FakePlayer {
  target: HTMLMediaElement;
  paused = true;
  ended = false;
  duration = 0;
  currentTime = 0;
  playbackRate = 1;
  volume = 1;
  muted = false;
  volumeAvailability = "available";
  textTrackList: never[] = [];
  isFullscreen = false;
  handlers: Handlers = {};
  destroy: Mock = vi.fn();
  subscribe: Mock = vi.fn(() => () => {});
  pause: Mock = vi.fn();
  playMock: Mock = vi.fn(() => Promise.resolve());
  play: Mock = this.playMock;
  seek: Mock = vi.fn(() => Promise.resolve(0));
  setVolume: Mock = vi.fn();
  setMuted: Mock = vi.fn();
  setPlaybackRate: Mock = vi.fn();
  selectSubtitlesTrack: Mock = vi.fn();
  requestFullscreen: Mock = vi.fn();
  exitFullscreen: Mock = vi.fn();
  constructor(readonly media: HTMLMediaElement) {
    this.target = media;
    fakePlayers.push(this);
  }
}

/** Every player created since the last `fakePlayers.length = 0`. */
export const fakePlayers: FakePlayer[] = [];
export const reapplyPlaybackRate: Mock = vi.fn();
const stopMediaElement: Mock = vi.fn();
const stopIfRouteLeftThisFile: Mock = vi.fn();
export const routeShowsMountedFile: Mock = vi.fn(() => true);

export const resolveMountedFileKey = (source?: string, path?: string) => ({
  source: source || "src",
  path: path ? (path.startsWith("/") ? path : `/${path}`) : "",
});
export const stripPlaybackTimeFromUrl = async (): Promise<void> => {};

export function useMediaPlayer(options: Options) {
  const lifecycle = {
    mountedFile: null as ReturnType<typeof resolveMountedFileKey> | null,
    tornDown: false,
    unmounted: false,
    mountInProgress: false,
  };
  let fake: FakePlayer | null = null;

  return {
    lifecycle,
    createPlayer: async () => {
      const media = options.getMediaElement();
      if (!media) return null;
      fake = new FakePlayer(media);
      options.player.value = fake as unknown as PlaybackStore;
      return options.player.value;
    },
    setupSharedEvents: (extra: Handlers = {}) => {
      if (fake) fake.handlers = extra;
    },
    onPlayerEvent: () => {},
    subscribeStore: (fn: () => void) => fake?.subscribe(fn),
    setupVolumeSliderFeedback: () => {},
    getActiveMediaElement: () => fake?.media ?? options.getMediaElement() ?? null,
    getContainerElement: () => null,
    stopMediaElement,
    releaseFile: () => options.onReleaseFile?.(),
    resumeFile: () => {},
    getReleasedFile: () => null,
    setMountedFile: (source?: string, path?: string) => {
      lifecycle.mountedFile = resolveMountedFileKey(source, path);
    },
    reapplyPlaybackRate,
    destroyPlayer: () => {
      fake?.destroy();
      fake = null;
      options.player.value = null;
    },
    stopIfRouteLeftThisFile,
    routeShowsMountedFile,
  };
}

/** Runs a composable inside a mounted component so lifecycle hooks work. */
export function withSetup<T>(setup: () => T): { result: T; app: App } {
  let result!: T;
  const app = createApp(
    defineComponent({
      setup() {
        result = setup();
        return () => h("div");
      },
    }),
  );
  app.mount(document.createElement("div"));
  return { result, app };
}

/** A full transcode session for the fields a test does not care about. */
export function transcodeSession(overrides: Partial<TranscodeSession> = {}): TranscodeSession {
  return {
    id: "session",
    source: "src",
    path: "/a.wmv",
    profile: "quality",
    state: "running",
    startedAt: 0,
    heartbeatIntervalSec: 12,
    ...overrides,
  };
}

/** A session status as the server answers it when transcoding is available. */
export function transcodeStatus(overrides: Partial<TranscodeStatus> = {}): TranscodeStatus {
  return { enabled: true, canStart: true, sessions: [], ...overrides };
}
