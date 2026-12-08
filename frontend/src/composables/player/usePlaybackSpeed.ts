import { reactive } from "vue";
import { resumeMediaAudioGraph, setMediaPitchRatio } from "@/player/audio/mediaAudioGraph.ts";
import { isPitchShiftSupported } from "@/player/audio/pitchShifter.ts";
import { MAX_PITCH_RATIO, MIN_PITCH_RATIO } from "@/player/audio/wsolaPitchShifter.ts";
import { mutations } from "@/store/index.ts";
import { readPlayerPreferences, writePlayerPreferences } from "./playerStorage.ts";
import type { PlaybackStore } from "./useMediaPlayer.ts";

export const SPEED_MIN = 0.25;
export const SPEED_MAX = 3;
export const SPEED_STEP = 0.01;
export const SPEED_BUTTON_STEP = 0.05;
export const PITCH_MIN = 30;
export const PITCH_MAX = 300;
export const PITCH_STEP = 1;
export const PITCH_BUTTON_STEP = 5;

export interface PlaybackSpeedState {
  speed: number;
  changePitch: boolean;
  manualPitch: boolean;
  pitchPercent: number;
}

export const defaultPlaybackSpeedState = (): PlaybackSpeedState => ({
  speed: 1,
  changePitch: false,
  manualPitch: false,
  pitchPercent: 100,
});

export const playbackSpeed = reactive<PlaybackSpeedState>(defaultPlaybackSpeedState());

type SpeedStore = Pick<PlaybackStore, "target" | "playbackRate" | "setPlaybackRate">;

interface SpeedTarget {
  store: SpeedStore;
  getMedia: () => HTMLMediaElement | null | undefined;
  isRateTemporary: () => boolean;
  onSpeedChange?: (rate: number) => void;
}

let target: SpeedTarget | null = null;

const NO_SHIFT_TOLERANCE = 0.002;

const roundRate = (rate: number) => Math.round(rate * 100) / 100;

type PitchMedia = HTMLMediaElement & { webkitPreservesPitch?: boolean };

function setPreservesPitch(media: HTMLMediaElement, value: boolean): void {
  const legacy = media as PitchMedia;
  if (legacy.webkitPreservesPitch !== undefined && !("preservesPitch" in media)) legacy.webkitPreservesPitch = value;
  else if (media.preservesPitch !== value) media.preservesPitch = value;
}

/** Manual pitch is in effect only when asked for and the browser can run the shifter */
export function isManualPitchActive(): boolean {
  return playbackSpeed.changePitch && playbackSpeed.manualPitch && isPitchShiftSupported();
}

/**
 * Change pitch off: browser default (pitch kept). On: the pitch follows the speed. Manual pitch on: the
 * element only resamples (no stretching of its own) and the shifter alone corrects the pitch from the
 * speed's to the chosen one, so its ratio is pitch / rate. A single stretching stage sounds much cleaner
 * than the browser stretching for the speed and the shifter stretching again for the pitch.
 */
function applyMediaSettings(media: HTMLMediaElement): void {
  setPreservesPitch(media, !playbackSpeed.changePitch);
  const ratio = playbackSpeed.pitchPercent / 100 / media.playbackRate;
  const bypass = !isManualPitchActive() || Math.abs(ratio - 1) < NO_SHIFT_TOLERANCE;
  setMediaPitchRatio(media, bypass ? null : Math.min(MAX_PITCH_RATIO, Math.max(MIN_PITCH_RATIO, ratio)));
}

/** Applies the speed state to the active player */
export function applyPlaybackSpeed(): void {
  if (!target?.store.target) return;
  const media = target.getMedia();
  if (media) applyMediaSettings(media);
  if (target.store.playbackRate !== playbackSpeed.speed) {
    target.store.setPlaybackRate(playbackSpeed.speed);
  }
}

/** Speed is saved by the playback preference sync */
function savePitchSettings(previous: PlaybackSpeedState): void {
  const { changePitch, manualPitch, pitchPercent } = playbackSpeed;
  if (changePitch === previous.changePitch && manualPitch === previous.manualPitch && pitchPercent === previous.pitchPercent) return;
  writePlayerPreferences({ changePitch, manualPitch, pitchPercent });
}

function restorePitchSettings(): void {
  const saved = readPlayerPreferences();
  if (saved.changePitch !== undefined) playbackSpeed.changePitch = saved.changePitch;
  if (saved.manualPitch !== undefined) playbackSpeed.manualPitch = saved.manualPitch;
  if (saved.pitchPercent !== undefined) {
    playbackSpeed.pitchPercent = Math.min(PITCH_MAX, Math.max(PITCH_MIN, Math.round(saved.pitchPercent)));
  }
}

export function setPlaybackSpeedState(patch: Partial<PlaybackSpeedState>): void {
  const previous = { ...playbackSpeed };
  Object.assign(playbackSpeed, patch);
  savePitchSettings(previous);
  applyPlaybackSpeed();
  if (playbackSpeed.speed !== previous.speed) target?.onSpeedChange?.(playbackSpeed.speed);
}

export function stepPlaybackSpeed(direction: number): void {
  const next = Math.round((playbackSpeed.speed + direction * SPEED_BUTTON_STEP) / SPEED_BUTTON_STEP) * SPEED_BUTTON_STEP;
  setPlaybackSpeedState({ speed: roundRate(Math.min(SPEED_MAX, Math.max(SPEED_MIN, next))) });
}

export function showPlaybackSpeedPrompt(): void {
  mutations.showPrompt({ name: "PlaybackSpeed" });
}

export function resetPlaybackSpeedState(): void {
  setPlaybackSpeedState(defaultPlaybackSpeedState());
}

/** Registers the active player - `sync` follows rate changes made elsewhere (shortcuts), long-press 2x speed is ignored */
export function bindPlaybackSpeed(
  store: SpeedStore,
  getMedia: SpeedTarget["getMedia"],
  isRateTemporary: () => boolean = () => false,
  onSpeedChange?: SpeedTarget["onSpeedChange"],
) {
  const bound: SpeedTarget = { store, getMedia, isRateTemporary, onSpeedChange };
  target = bound;
  restorePitchSettings();
  const media = getMedia();
  if (media) applyMediaSettings(media);
  const onMediaChange = () => applyMediaSettings(media as HTMLMediaElement);
  media?.addEventListener("loadedmetadata", onMediaChange);
  media?.addEventListener("ratechange", onMediaChange);
  media?.addEventListener("play", resumeMediaAudioGraph);
  return {
    sync(): void {
      if (!store.target || bound.isRateTemporary()) return;
      const rate = roundRate(store.playbackRate);
      if (rate !== playbackSpeed.speed) playbackSpeed.speed = rate;
    },
    unbind(): void {
      media?.removeEventListener("loadedmetadata", onMediaChange);
      media?.removeEventListener("ratechange", onMediaChange);
      media?.removeEventListener("play", resumeMediaAudioGraph);
      if (target === bound) target = null;
    },
  };
}
