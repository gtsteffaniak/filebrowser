import type { VideoPlayerStore } from "@videojs/html";
import { readPlayerPreferences, writePlayerPreferences } from "./playerStorage.ts";

type PlaybackPreferenceStore = Pick<
  VideoPlayerStore,
  "target" | "volume" | "muted" | "playbackRate" | "volumeAvailability" | "setVolume" | "setMuted" | "setPlaybackRate"
>;

/** Restores volume, muted and speed once the store is attached to the media, then saves their changes */
export function createPlaybackPreferenceSync(
  store: PlaybackPreferenceStore,
  getMedia: () => HTMLMediaElement | null | undefined,
  isRateTemporary: () => boolean = () => false,
): () => void {
  let restored = false;
  let last = { volume: store.volume, muted: store.muted, playbackRate: store.playbackRate };

  return () => {
    if (!store.target) {
      return;
    }
    if (!restored) {
      restored = true;
      const saved = readPlayerPreferences();
      if (saved.volume !== undefined && store.volumeAvailability !== "unsupported") {
        store.setVolume(saved.volume);
      }
      if (saved.muted) {
        store.setMuted(true);
      }
      if (saved.playbackRate !== undefined) {
        store.setPlaybackRate(saved.playbackRate);
        // A new `src` resets the rate to `defaultPlaybackRate`, which would be saved as the user's choice.
        const media = getMedia();
        if (media) media.defaultPlaybackRate = saved.playbackRate;
      }
      last = { volume: store.volume, muted: store.muted, playbackRate: store.playbackRate };
      return;
    }
    const next = { volume: store.volume, muted: store.muted, playbackRate: store.playbackRate };
    if (isRateTemporary()) next.playbackRate = last.playbackRate;
    if (next.volume === last.volume && next.muted === last.muted && next.playbackRate === last.playbackRate) {
      return;
    }
    if (next.playbackRate !== last.playbackRate) {
      const media = getMedia();
      if (media) media.defaultPlaybackRate = next.playbackRate;
    }
    last = next;
    writePlayerPreferences(next);
  };
}

type CaptionPreferenceStore = Pick<VideoPlayerStore, "target" | "textTrackList" | "selectSubtitlesTrack">;
type TextTrackList = CaptionPreferenceStore["textTrackList"];

function isCaptionTrack(track: TextTrackList[number]): boolean {
  return track.kind === "captions" || track.kind === "subtitles";
}

/** Restores the saved caption language, then saves what the user selects. Tracks are matched by language */
export function createCaptionPreferenceSync(store: CaptionPreferenceStore) {
  let pending = true;
  let previousList: TextTrackList | null = null;
  let shown: string | null = null;
  let settling = false;

  function sync(): void {
    if (!store.target) {
      return;
    }
    const tracks = store.textTrackList.filter(isCaptionTrack);
    if (pending) {
      if (store.textTrackList === previousList || tracks.length === 0) {
        return;
      }
      pending = false;
      const wanted = readPlayerPreferences().captionLanguage ?? null;
      const match = wanted === null ? undefined : tracks.find((track) => track.language === wanted);
      store.selectSubtitlesTrack(match?.id ?? null);
      shown = match?.language ?? null;
      settling = match !== undefined;
      return;
    }
    const language = tracks.find((track) => track.mode === "showing")?.language ?? null;
    if (settling) {
      if (language === null) {
        return;
      }
      settling = false;
    }
    if (language === shown) {
      return;
    }
    shown = language;
    // A track without a language cannot be found again, so it's not saved.
    if (language !== "") {
      writePlayerPreferences({ captionLanguage: language });
    }
  }

  /** Call when the next file tracks are about to replace the current ones */
  function expectNewTracks(): void {
    pending = true;
    settling = false;
    previousList = store.textTrackList;
  }

  return { sync, expectNewTracks };
}
