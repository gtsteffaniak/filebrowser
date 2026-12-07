import { TRANSCODE_HLS_MODES, type TranscodeHlsMode } from "@/player/transcoding/transcodeMode.ts";
import { getObjectProperty } from "@/utils/browser/object.js";
import { parseTranscodeModeFromQuery } from "@/player/playback/playbackQuery.ts";
import type { PlaybackQuery } from "@/player/playback/playbackQuery.ts";

const PLAYER_STORAGE_KEY = "filebrowser.player";
const DESKTOP_PANEL_KEY = "player.showDesktopPanel";
const MOBILE_LYRICS_KEY = "player.showMobileLyrics";
const ALBUM_ART_SIZE_KEY = "player.albumArtSize";
const SIDE_PANEL_TAB_KEY = "player.panelTab";

export const CAPTION_SIZE_IDS = ["small", "medium", "large", "xlarge"] as const;
export type CaptionSize = (typeof CAPTION_SIZE_IDS)[number];

function asCaptionSize(value: string): CaptionSize | undefined {
  return CAPTION_SIZE_IDS.find((known) => known === value);
}

export function isCaptionSize(value: string): value is CaptionSize {
  return asCaptionSize(value) !== undefined;
}

export interface PlayerPreferences {
  volume?: number;
  muted?: boolean;
  playbackRate?: number;
  changePitch?: boolean;
  manualPitch?: boolean;
  pitchPercent?: number;
  /** Language of the caption track the user last chose, becomes `null` if they turned captions off */
  captionLanguage?: string | null;
  captionSize?: CaptionSize;
}

/** Reads the saved player data - a missing value or malformed is left out */
export function readPlayerPreferences(): PlayerPreferences {
  const raw = safeRead(() => localStorage, PLAYER_STORAGE_KEY);
  if (!raw) {
    return {};
  }
  try {
    const data = JSON.parse(raw);
    const prefs: PlayerPreferences = {};
    const volume = getObjectProperty(data, "volume");
    if (typeof volume === "number" && volume >= 0 && volume <= 1) {
      prefs.volume = volume;
    }
    const muted = getObjectProperty(data, "muted");
    if (typeof muted === "boolean") {
      prefs.muted = muted;
    }
    const rate = getObjectProperty(data, "playbackRate");
    if (typeof rate === "number" && rate > 0 && rate <= 16) {
      prefs.playbackRate = rate;
    }
    const changePitch = getObjectProperty(data, "changePitch");
    if (typeof changePitch === "boolean") {
      prefs.changePitch = changePitch;
    }
    const manualPitch = getObjectProperty(data, "manualPitch");
    if (typeof manualPitch === "boolean") {
      prefs.manualPitch = manualPitch;
    }
    const pitchPercent = getObjectProperty(data, "pitchPercent");
    if (typeof pitchPercent === "number" && Number.isFinite(pitchPercent)) {
      prefs.pitchPercent = pitchPercent;
    }
    const language = getObjectProperty(data, "captionLanguage");
    if (typeof language === "string" || language === null) {
      prefs.captionLanguage = language;
    }
    const size = getObjectProperty(data, "captionSize");
    if (typeof size === "string") {
      prefs.captionSize = asCaptionSize(size);
    }
    return prefs;
  } catch {
    return {};
  }
}

/** Merges into the saved player data without dropping the other fields */
export function writePlayerPreferences(partial: PlayerPreferences): void {
  safeWrite(() => localStorage, PLAYER_STORAGE_KEY, JSON.stringify({ ...readPlayerPreferences(), ...partial }));
}

export function getStoredCaptionSize(): CaptionSize {
  return readPlayerPreferences().captionSize ?? "medium";
}

export function setStoredCaptionSize(id: CaptionSize): void {
  writePlayerPreferences({ captionSize: id });
}

function safeRead(storage: () => Storage, key: string): string | null {
  try {
    return storage().getItem(key);
  } catch {
    return null;
  }
}

function safeWrite(storage: () => Storage, key: string, value: string): void {
  try {
    storage().setItem(key, value);
  } catch {
    /* ignore */
  }
}

export function readDesktopPanelOpen(): boolean {
  return safeRead(() => localStorage, DESKTOP_PANEL_KEY) === "1";
}

export function writeDesktopPanelOpen(open: boolean): void {
  safeWrite(() => localStorage, DESKTOP_PANEL_KEY, open ? "1" : "0");
}

export function readMobileLyricsOpen(): boolean {
  return safeRead(() => sessionStorage, MOBILE_LYRICS_KEY) === "1";
}

export function writeMobileLyricsOpen(open: boolean): void {
  safeWrite(() => sessionStorage, MOBILE_LYRICS_KEY, open ? "1" : "0");
}

export function readSidePanelTab(): string | null {
  return safeRead(() => localStorage, SIDE_PANEL_TAB_KEY);
}

export function writeSidePanelTab(tab: string): void {
  safeWrite(() => localStorage, SIDE_PANEL_TAB_KEY, tab);
}

export function readAlbumArtSize(): number {
  return Number.parseFloat(safeRead(() => sessionStorage, ALBUM_ART_SIZE_KEY) ?? "") || 24;
}

export function writeAlbumArtSize(size: number): void {
  safeWrite(() => sessionStorage, ALBUM_ART_SIZE_KEY, size.toString());
}

/** localStorage key for the preferred HLS transcode profile. */
export const TRANSCODE_PREFERENCE_STORAGE_KEY = "filebrowser.transcodeMode";

export const DEFAULT_TRANSCODE_MODE: TranscodeHlsMode = "quality";

function asHlsMode(value: string | null): TranscodeHlsMode | undefined {
  return TRANSCODE_HLS_MODES.find((known) => known === value);
}

export function loadPreferredTranscodeMode(): TranscodeHlsMode {
  return asHlsMode(safeRead(() => localStorage, TRANSCODE_PREFERENCE_STORAGE_KEY)) ?? DEFAULT_TRANSCODE_MODE;
}

/** URL transcode param wins - otherwise localStorage */
export function resolveTranscodeModeForPlayback(query: PlaybackQuery | undefined): TranscodeHlsMode {
  return parseTranscodeModeFromQuery(query) ?? loadPreferredTranscodeMode();
}

export function savePreferredTranscodeMode(mode: string): void {
  const valid = asHlsMode(mode);
  if (valid) {
    safeWrite(() => localStorage, TRANSCODE_PREFERENCE_STORAGE_KEY, valid);
  }
}
