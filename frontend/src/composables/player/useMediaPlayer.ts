import type { VideoPlayerStore } from "@videojs/html";
import { type ShallowRef, watch } from "vue";
import { router } from "@/router/index.ts";
import { mutations, state } from "@/store/index.ts";
import { buildPlaybackQueryPatch, playbackQueryChanged } from "@/player/playback/playbackQuery.ts";
import { getEndOfMediaAction, navigatePlaybackQueue } from "@/player/playback/playbackQueue.ts";
import { buildItemUrl, extractSourceFromPath, removeTrailingSlash } from "@/utils/files/url.js";

function decodePathSafely(path: string): string {
  try {
    return decodeURIComponent(path);
  } catch (_) {
    return path;
  }
}

/** What the composables shared by the audio and video players read from either store. */
export type PlaybackStore = Pick<
  VideoPlayerStore,
  | "target"
  | "subscribe"
  | "paused"
  | "ended"
  | "currentTime"
  | "duration"
  | "playbackRate"
  | "volume"
  | "muted"
  | "play"
  | "pause"
  | "seek"
  | "setVolume"
  | "setMuted"
  | "setPlaybackRate"
>;

export interface MountedFileKey {
  source: string;
  path: string;
}

/** The props both players take, besides what only one of them needs. */
export interface PlayerFile {
  name?: string;
  type?: string;
  path?: string;
  source?: string;
}

export type PlayerEmits = {
  "playback-start": [];
  "navigate-previous": [];
  "navigate-next": [];
  "close-preview": [];
};

/** Drops the `time` query param so a reload does not seek to a stale position. */
export async function stripPlaybackTimeFromUrl(): Promise<void> {
  const route = router.currentRoute.value;
  const nextQuery = buildPlaybackQueryPatch(route.query, { time: null });
  if (!playbackQueryChanged(route.query, nextQuery)) return;
  await router.replace({ path: route.path, query: nextQuery, hash: route.hash });
}

/** The source/path a player instance mounts for; used to detect a route change away from it. */
export function resolveMountedFileKey(source?: string, path?: string): MountedFileKey {
  return {
    source: source || (state.sources?.current as string | undefined) || "",
    path: path ? (path.startsWith("/") ? path : `/${path}`) : "",
  };
}

export type MediaKind = "audio" | "video";

interface MediaPlayerOptions<Store extends PlaybackStore> {
  /** Decides which player element (`<video-player>` or `<audio-player>`) is awaited. */
  kind: MediaKind;
  player: ShallowRef<Store | null>;
  /** The `<video-player>` / `<audio-player>` element rendered by the component. */
  getPlayerElement: () => { readonly store: Store } | null | undefined;
  /** The <audio>/<video> element rendered by the component. */
  getMediaElement: () => HTMLMediaElement | null | undefined;
  /** Source/path of the file currently requested (may be cleared during a close). */
  getRequestedFile: () => { source?: string; path?: string } | null | undefined;
  /** Called on play, pause, seek and the other events that change what the media session reports. */
  onPlaybackState: () => void;
  /** Full teardown of the owning component state (called when the route left the file). */
  destroy: () => void;
  /** Runs before an element is stopped, e.g. to cancel a pending stream attach. */
  beforeStopMedia?: () => void;
  /** Runs after the element is stopped by `releaseFile`, e.g. to end a transcode session. */
  onReleaseFile?: () => void;
  restoreSource?: () => void | Promise<void>;
}

/** Connects the Video.js store, wires its events, stops and releases the media, and ends/advances playback. */
export function useMediaPlayer<Store extends PlaybackStore>(options: MediaPlayerOptions<Store>) {
  const { player } = options;
  let releasedFor: MountedFileKey | null = null;
  const cleanups: Array<() => void> = [];

  const lifecycle: {
    mountedFile: MountedFileKey | null;
    tornDown: boolean;
    unmounted: boolean;
    mountInProgress: boolean;
  } = { mountedFile: null, tornDown: false, unmounted: false, mountInProgress: false };

  /** Waits for the player element to be defined and exposes its store. Null when torn down meanwhile or without an element. */
  async function createPlayer(): Promise<Store | null> {
    await customElements.whenDefined(options.kind === "video" ? "video-player" : "audio-player");
    const element = options.getPlayerElement();
    if (!element || lifecycle.tornDown) return null;
    player.value = element.store;
    return player.value;
  }

  /** Listens on the media element; `destroyPlayer` removes every listener. */
  function onPlayerEvent(event: keyof HTMLMediaElementEventMap, fn: () => void): void {
    const media = options.getMediaElement();
    if (!media) return;
    media.addEventListener(event, fn);
    cleanups.push(() => media.removeEventListener(event, fn));
  }

  /** Reports store changes; `destroyPlayer` unsubscribes. */
  function subscribeStore(fn: () => void): void {
    const store = player.value;
    if (!store) return;
    cleanups.push(store.subscribe(fn));
  }

  /** The events both players handle the same way; `extra` runs after the shared handling of play, pause and timeupdate. */
  function setupSharedEvents(extra: { play?: () => void; pause?: () => void; timeupdate?: () => void } = {}): void {
    const current = player.value;
    if (!current) return;
    mutations.setPlaybackState(!current.paused);
    const events: [keyof HTMLMediaElementEventMap, () => void][] = [
      ["ended", handleMediaEnd],
      [
        "play",
        () => {
          mutations.setPlaybackState(true);
          options.onPlaybackState();
          extra.play?.();
        },
      ],
      [
        "pause",
        () => {
          mutations.setPlaybackState(false);
          options.onPlaybackState();
          extra.pause?.();
        },
      ],
      [
        "timeupdate",
        () => {
          options.onPlaybackState();
          extra.timeupdate?.();
        },
      ],
      ["seeked", options.onPlaybackState],
      ["loadedmetadata", options.onPlaybackState],
      ["ratechange", options.onPlaybackState],
      ["canplay", options.onPlaybackState],
    ];
    for (const [event, handler] of events) {
      onPlayerEvent(event, handler);
    }
  }
  function setupVolumeSliderFeedback(): void {
    const container = getContainerElement();
    const store = player.value;
    if (!container || !store) return;
    let dragging = false;
    let wheelUntil = 0;
    let last = { volume: store.volume, muted: store.muted };
    const onDragStart = (event: Event): void => {
      dragging = event.target instanceof Element && event.target.closest("media-volume-slider") !== null;
    };
    const onDragEnd = (): void => {
      dragging = false;
    };
    const onWheel = (event: Event): void => {
      if (event.target instanceof Element && event.target.closest("media-volume-slider")) wheelUntil = performance.now() + 300;
    };
    container.addEventListener("wheel", onWheel, { passive: true });
    container.addEventListener("drag-start", onDragStart);
    container.addEventListener("drag-end", onDragEnd);
    cleanups.push(() => {
      container.removeEventListener("wheel", onWheel);
      container.removeEventListener("drag-start", onDragStart);
      container.removeEventListener("drag-end", onDragEnd);
    });
    subscribeStore(() => {
      const next = { volume: store.volume, muted: store.muted };
      const changed = next.volume !== last.volume || next.muted !== last.muted;
      last = next;
      if ((dragging || performance.now() < wheelUntil) && changed) {
        container.dispatchEvent(new KeyboardEvent("keydown", { key: "F13", code: "F13", bubbles: true, cancelable: true }));
      }
    });
  }

  function getActiveMediaElement(): HTMLMediaElement | null {
    return options.getMediaElement() ?? null;
  }

  /** The skin's `<media-container>`: the fullscreen target and the layout root. */
  function getContainerElement(): HTMLElement | null {
    return options.getMediaElement()?.closest<HTMLElement>("media-container") ?? null;
  }

  function stopMediaElement(media: HTMLMediaElement | null = null): void {
    const el = media ?? getActiveMediaElement();
    if (!el) {
      return;
    }
    options.beforeStopMedia?.();
    try {
      el.pause();
    } catch (_) {
      // ignore
    }
    mutations.setPlaybackState(false);
    el.removeAttribute("src");
    try {
      el.load();
    } catch (_) {
      // ignore
    }
  }

  /** Stops the current file and keeps the player alive; the playback rate survives the `load()`. */
  function releaseFile(intendedRate?: number): void {
    const media = getActiveMediaElement();
    if (media) media.defaultPlaybackRate = intendedRate ?? media.playbackRate;
    stopMediaElement(media);
    options.onReleaseFile?.();
    releasedFor = lifecycle.mountedFile;
  }
  function resumeFile(): void {
    releasedFor = null;
  }
  function getReleasedFile(): MountedFileKey | null {
    return releasedFor;
  }

  /** Marks the file the instance now plays, for the route-leave check. */
  function setMountedFile(source?: string, path?: string): void {
    lifecycle.mountedFile = resolveMountedFileKey(source, path);
  }

  /** Re-applies the rate kept by `releaseFile`; call after attaching the next source. */
  function reapplyPlaybackRate(): void {
    const media = getActiveMediaElement();
    if (!media) return;
    const rate = media.defaultPlaybackRate || 1;
    if (player.value?.target) player.value.setPlaybackRate(rate);
    else media.playbackRate = rate;
  }

  /** Removes listeners, stops the element and drops the store. No-op without a store. */
  function destroyPlayer(media: HTMLMediaElement | null): void {
    const current = player.value;
    if (!current) {
      stopMediaElement(media);
      return;
    }
    for (const cleanup of cleanups.splice(0)) cleanup();
    stopMediaElement(media);
    player.value = null;
    // hls.js can re-attach its MediaSource while the element is torn down; stop the
    // element once more so no audio survives the unmount.
    stopMediaElement(media);
  }

  function restoreSourceIfReleased(): void {
    if (!releasedFor || releasedFor !== lifecycle.mountedFile) {
      return;
    }
    releasedFor = null;
    void options.restoreSource?.();
  }

  function getRouteCheckFile(): { source?: string; path?: string } {
    const requested = options.getRequestedFile();
    const mounted = lifecycle.mountedFile;
    return { source: mounted?.source ?? requested?.source, path: mounted?.path ?? requested?.path };
  }

  function routeShowsMountedFile(): boolean {
    const { source: mountedSource, path: mountedPath } = getRouteCheckFile();
    if (!mountedPath) return false;
    const { source, path } = resolveMountedFileKey(mountedSource, mountedPath);
    const current = (state.route.path as string).split("#", 1)[0] ?? "";
    const routeName = state.route.name;
    if (routeName === "PublicShare") {
      return (
        decodePathSafely(removeTrailingSlash(current)) ===
        decodePathSafely(removeTrailingSlash(buildItemUrl(source, path)))
      );
    }
    if (routeName !== "Files") return false;
    const route = extractSourceFromPath(current, Object.keys(state.sources?.info ?? {}));
    return (
      decodePathSafely(route.source) === source &&
      removeTrailingSlash(decodePathSafely(route.path)) === removeTrailingSlash(path)
    );
  }

  function stopIfRouteLeftThisFile(): void {
    if (lifecycle.tornDown) {
      return;
    }
    if (!getRouteCheckFile().path) {
      options.destroy();
      return;
    }
    if (routeShowsMountedFile()) {
      restoreSourceIfReleased();
      return;
    }
    if (releasedFor && releasedFor === lifecycle.mountedFile) {
      return;
    }
    releaseFile();
  }

  function togglePlayPause(): void {
    if (lifecycle.tornDown) {
      return;
    }
    const store = player.value;
    if (store?.target) {
      if (store.paused) void store.play();
      else store.pause();
      return;
    }
    const media = options.getMediaElement();
    if (!media) return;
    if (media.paused) media.play();
    else media.pause();
  }

  function restartCurrentFile(): void {
    const store = player.value;
    if (!store?.target) return;
    void store.seek(0);
    void store.play();
  }

  function handleMediaEnd(): void {
    mutations.setPlaybackState(false);
    const { queue, currentIndex, loop } = state.playbackQueue;
    const action = getEndOfMediaAction(queue, currentIndex, loop);
    if (action === "next") {
      navigatePlaybackQueue(1);
    } else if (action === "restart") {
      restartCurrentFile();
    }
  }

  watch(
    () => state.playbackQueue.shouldTogglePlayPause || false,
    (newVal, oldVal) => {
      if (newVal !== oldVal) togglePlayPause();
    },
  );
  watch(() => state.route.path, stopIfRouteLeftThisFile);

  return {
    lifecycle,
    setupSharedEvents,
    createPlayer,
    onPlayerEvent,
    subscribeStore,
    setupVolumeSliderFeedback,
    getActiveMediaElement,
    getContainerElement,
    stopMediaElement,
    releaseFile,
    resumeFile,
    getReleasedFile,
    setMountedFile,
    reapplyPlaybackRate,
    destroyPlayer,
    stopIfRouteLeftThisFile,
    routeShowsMountedFile,
  };
}
