import type { ShallowRef } from "vue";
import type { EmbeddedMetadata } from "@/composables/player/useEmbeddedArtwork.ts";
import type { PlaybackStore } from "@/composables/player/useMediaPlayer.ts";
import { state } from "@/store/index.ts";
import { globalVars } from "@/utils/config/constants.ts";
import { getNextItem, navigatePlaybackQueue } from "@/player/playback/playbackQueue.ts";

let mediaSessionOwner = 0;

export interface MediaSessionInfo {
  title: string;
  artist: string;
  album: string;
  artworkSrc?: string;
}

export function buildMediaSessionInfo(
  metadata: EmbeddedMetadata | null,
  fallbackTitle: string,
  artworkSrc?: string,
): MediaSessionInfo {
  return {
    title: metadata?.title || fallbackTitle,
    artist: metadata?.artist || globalVars.name || "Filebrowser Quantum",
    album: metadata?.album || "",
    artworkSrc,
  };
}

/** Browser Media Session metadata, transport handlers and playback state for one player. */
export function useMediaSession(player: Readonly<ShallowRef<PlaybackStore | null>>) {
  let ownerId = 0;

  function owns(): boolean {
    return ownerId > 0 && ownerId === mediaSessionOwner;
  }

  function updateMediaSessionNavHandlers(): void {
    if (!("mediaSession" in navigator) || !owns()) return;
    const { queue, currentIndex, loop } = state.playbackQueue;
    const hasPrevious = queue.length > 1 && !!getNextItem(queue, currentIndex, loop, -1);
    const hasNext = queue.length > 1 && !!getNextItem(queue, currentIndex, loop, 1);
    try {
      navigator.mediaSession.setActionHandler(
        "previoustrack",
        hasPrevious ? () => navigatePlaybackQueue(-1) : null,
      );
    } catch (_e) {
      /* ignore */
    }
    try {
      navigator.mediaSession.setActionHandler(
        "nexttrack",
        hasNext ? () => navigatePlaybackQueue(1) : null,
      );
    } catch (_e) {
      /* ignore */
    }
  }

  function updateMediaSessionPlaybackState(): void {
    if (!("mediaSession" in navigator)) return;
    if (!owns()) return;
    const current = player.value;
    if (current) {
      navigator.mediaSession.playbackState = current.paused ? "paused" : "playing";
      if (navigator.mediaSession.setPositionState) {
        navigator.mediaSession.setPositionState({
          duration: current.duration,
          playbackRate: current.playbackRate || 1,
          position: current.currentTime,
        });
      }
    }
  }

  /** Per-file part: the title, artist, album and artwork shown by the browser. */
  function updateMediaSessionMetadata(info: MediaSessionInfo): void {
    if (!("mediaSession" in navigator) || !owns()) return;
    // Fresh fallback URL with a timestamp to prevent caching issues
    const fallbackIcon: string = globalVars.loginIcon;
    const timestamp = Date.now();
    const fallbackUrl = fallbackIcon.includes("?")
      ? `${fallbackIcon}&t=${timestamp}`
      : `${fallbackIcon}?t=${timestamp}`;
    navigator.mediaSession.metadata = new MediaMetadata({
      title: info.title,
      artist: info.artist,
      album: info.album,
      artwork: [{ src: info.artworkSrc || fallbackUrl }],
    });
  }

  /** One-time part (per player): takes the session over and registers the handlers, then sets the metadata. */
  function setupMediaSession(info: MediaSessionInfo): void {
    if (!("mediaSession" in navigator) || !player.value) return;
    ownerId = ++mediaSessionOwner;
    updateMediaSessionMetadata(info);
    const actionHandlers: [MediaSessionAction, MediaSessionActionHandler][] = [
      ["play", () => player.value?.play()],
      ["pause", () => player.value?.pause()],
      [
        "seekbackward",
        (details) => {
          const current = player.value;
          if (current) void current.seek(Math.max(0, current.currentTime - (details.seekOffset || 10)));
        },
      ],
      [
        "seekforward",
        (details) => {
          const current = player.value;
          if (current) void current.seek(Math.min(current.duration, current.currentTime + (details.seekOffset || 10)));
        },
      ],
      [
        "seekto",
        (details) => {
          if (player.value && details.seekTime !== undefined) {
            void player.value.seek(details.seekTime);
          }
        },
      ],
    ];
    for (const [action, handler] of actionHandlers) {
      try {
        navigator.mediaSession.setActionHandler(action, handler);
      } catch (e) {
        console.warn(`The media session action "${String(action)}" is not supported`, e);
      }
    }
    updateMediaSessionNavHandlers();
    updateMediaSessionPlaybackState();
  }

  function clearMediaSession(): void {
    if (!("mediaSession" in navigator)) return;
    if (!owns()) return;
    navigator.mediaSession.metadata = null;
    const actions: MediaSessionAction[] = [
      "play",
      "pause",
      "previoustrack",
      "nexttrack",
      "seekbackward",
      "seekforward",
      "seekto",
      "stop",
    ];
    for (const action of actions) {
      navigator.mediaSession.setActionHandler(action, null);
    }
    if (navigator.mediaSession.setPositionState) {
      navigator.mediaSession.setPositionState(undefined);
    }
    navigator.mediaSession.playbackState = "none";
    ownerId = 0;
  }

  return {
    setupMediaSession,
    updateMediaSessionMetadata,
    updateMediaSessionNavHandlers,
    updateMediaSessionPlaybackState,
    clearMediaSession,
  };
}
