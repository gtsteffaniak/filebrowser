import { getSubtitleContent, getSubtitleWindow } from "@/api/media.ts";
import type { SubtitleTrack } from "@/store/types.ts";
import { convertToVTT, getSubtitleFormatExtension } from "../tracks/subtitles.ts";

// Keep in step with SubtitleWindowSeconds in the backend
const windowSeconds = 12;
const retryDelay = 2000;

export interface ParsedSubtitleCue {
  start: number;
  end: number;
  text: string;
  settings: string[];
}

/** The part of a TextTrack that SubtitlePlayback uses */
export type CueTrack = Pick<TextTrack, "addCue" | "removeCue">;

export interface SubtitlePlaybackUpdate {
  subtitle?: SubtitleTrack | undefined;
  track?: CueTrack | null | undefined;
  awaitingPlayback?: boolean | undefined;
  time?: number | undefined;
  duration?: number | undefined;
  seek?: boolean | undefined;
}

function timestamp(value: string): number {
  return value.split(":").reduce((seconds, field) => seconds * 60 + Number(field), 0);
}

export function parseSubtitleCues(vtt: string): ParsedSubtitleCue[] {
  const cues: ParsedSubtitleCue[] = [];
  for (const block of vtt.replace(/\r/g, "").split(/\n\n+/)) {
    const lines = block.split("\n");
    const timingIndex = lines.findIndex((line) => line.includes(" --> "));
    const timingLine = lines[timingIndex];
    if (timingLine === undefined || !/^\d/.test(timingLine)) continue;
    const [from, toAndSettings] = timingLine.split(" --> ");
    const [to, ...settings] = (toAndSettings ?? "").trim().split(/\s+/);
    if (from === undefined || to === undefined) continue;
    const start = timestamp(from);
    const end = timestamp(to);
    if (!Number.isFinite(start) || !Number.isFinite(end) || end <= start) continue;
    cues.push({ start, end, text: lines.slice(timingIndex + 1).join("\n"), settings });
  }
  return cues;
}

/** True for a WebVTT setting value like `50%` or `50%,start` */
function isPercentage(value: string | undefined): value is string {
  return !!value?.split(",")[0]?.endsWith("%");
}

function applySettings(cue: VTTCue, settings: string[]): void {
  for (const setting of settings) {
    const [name, value] = setting.split(":");
    switch (name) {
      case "align":
        if (value) cue.align = value as AlignSetting;
        break;
      case "vertical":
        if (value) cue.vertical = value as DirectionSetting;
        break;
      case "size":
        if (isPercentage(value)) cue.size = Number.parseFloat(value);
        break;
      case "position":
        if (isPercentage(value)) cue.position = Number.parseFloat(value);
        break;
      case "line":
        if (value === "auto" || !value) break;
        cue.snapToLines = !isPercentage(value);
        cue.line = Number.parseFloat(value);
        break;
    }
  }
}

export class SubtitlePlayback {
  /** Object URLs of loaded external subtitles by subtitle name */
  urls: Record<string, string> = Object.create(null);
  /** The in-flight request */
  pending: AbortController | null = null;

  private readonly source: string;
  private readonly path: string;
  private readonly loaded = new Set<number>();
  private readonly cues = new Map<string, VTTCue>();
  private selection: string | null = null;
  private retryTimer: ReturnType<typeof setTimeout> | null = null;
  private latestUpdate: SubtitlePlaybackUpdate | null = null;
  private track: CueTrack | null = null;

  constructor(source: string, path: string) {
    this.source = source;
    this.path = path;
  }

  update({ subtitle, track, awaitingPlayback, time, duration, seek }: SubtitlePlaybackUpdate): void {
    const embedded = !!subtitle?.embedded;
    const key = subtitle && (!embedded || !awaitingPlayback)
      ? JSON.stringify([subtitle.name, embedded]) : null;
    if (this.selection !== key || (embedded && (seek || (this.track && this.track !== track)))) {
      this.reset();
      this.selection = key;
    }
    this.latestUpdate = key ? { subtitle, track, awaitingPlayback, time, duration } : null;
    if (!key || !subtitle || this.pending || this.retryTimer !== null) return;

    if (!embedded) {
      if (!this.urls[subtitle.name]) {
        this.request(async (signal) => {
          const content = await getSubtitleContent(this.source, this.path, subtitle.name, subtitle.embedded);
          if (!content || signal.aborted) return;
          const vtt = content.startsWith("WEBVTT") ? content
            : convertToVTT(getSubtitleFormatExtension(subtitle.name), content);
          this.urls[subtitle.name] = URL.createObjectURL(new Blob([vtt], { type: "text/vtt" }));
        });
      }
      return;
    }
    if (!track || time === undefined || !Number.isFinite(time) || time < 0) return;
    this.track = track;

    // In normal playback, retain a cue across the window boundary until it ends.
    for (const [id, cue] of this.cues) {
      if (cue.endTime >= time - windowSeconds) continue;
      track.removeCue(cue);
      this.cues.delete(id);
    }
    const current = Math.floor(time / windowSeconds) * windowSeconds;
    const windowStart = this.loaded.has(current) ? current + windowSeconds : current;
    if (this.loaded.has(windowStart) || (duration !== undefined && Number.isFinite(duration) && windowStart >= duration)) return;

    this.request(async (signal) => {
      const vtt = await getSubtitleWindow(this.source, this.path, subtitle.name, windowStart, signal);
      if (signal.aborted) return;
      for (const { start, end, text, settings } of parseSubtitleCues(vtt)) {
        const id = JSON.stringify([start, end, text, settings]);
        if (this.cues.has(id)) continue;
        const cue = new VTTCue(start, end, text);
        try {
          applySettings(cue, settings);
        } catch {
          // A malformed optional WebVTT setting must not suppress the cue.
        }
        track.addCue(cue);
        this.cues.set(id, cue);
      }
      this.loaded.add(windowStart);
    });
  }

  private request(load: (signal: AbortSignal) => Promise<void>): void {
    const request = new AbortController();
    this.pending = request;
    void load(request.signal).catch(() => {
      if (request.signal.aborted || this.pending !== request) return;
      this.retryTimer = setTimeout(() => {
        this.retryTimer = null;
        if (this.latestUpdate) this.update(this.latestUpdate);
      }, retryDelay);
    }).finally(() => {
      if (this.pending === request) this.pending = null;
    });
  }

  private reset(): void {
    this.pending?.abort();
    this.pending = null;
    if (this.retryTimer !== null) clearTimeout(this.retryTimer);
    this.retryTimer = null;
    this.latestUpdate = null;
    for (const cue of this.cues.values()) this.track?.removeCue(cue);
    this.cues.clear();
    this.loaded.clear();
    this.track = null;
    for (const url of Object.values(this.urls)) {
      URL.revokeObjectURL(url);
    }
    this.urls = Object.create(null);
  }

  dispose(): void {
    this.reset();
    this.selection = null;
  }
}
