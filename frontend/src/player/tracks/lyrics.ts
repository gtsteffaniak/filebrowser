// the supported formats are: lyricsfile (yaml/yml), ttml, elrc, lrc, srt, vtt, or embedded (in that exact order)
// coming from the backend. lyricsfile, ttml and elrc can have `words` for word by word highlight.

import { parseElrc, parseLrc } from "./lyrics/lrc.ts";
import { parseLyricsfile } from "./lyrics/lyricsfile.ts";
import { extractMeta } from "./lyrics/metadata.ts";
import { parseSrtVtt } from "./lyrics/srtVtt.ts";
import { parseTtml } from "./lyrics/ttml.ts";

export interface LyricWord {
  text: string;
  timestamp: number;
}

export interface LyricLine {
  text: string;
  timestamp: number;
  untimed?: true;
  words?: LyricWord[];
}

export interface LyricsMeta {
  title?: string;
  artist?: string;
}

export type LyricLines = LyricLine[] & { lrcMeta?: LyricsMeta };

export function isSyncedLyrics(lyrics: LyricLine[]): boolean {
  return lyrics.some((line) => !line.untimed);
}

export function parseLyrics(raw: string, format: string = "lrc"): LyricLines {
  if (!raw) return [];
  let lines: LyricLines;
  switch (format) {
    case "yaml":
    case "yml":
      lines = parseLyricsfile(raw);
      break;
    case "ttml":
      lines = parseTtml(raw);
      break;
    case "srt":
    case "vtt":
      lines = parseSrtVtt(raw);
      break;
    case "elrc":
      lines = parseElrc(raw);
      break;
    default:
      lines = parseLrc(raw);
  }
  Object.defineProperty(lines, "lrcMeta", {
    value: extractMeta(raw, format),
    enumerable: false,
    configurable: true,
    writable: true,
  });
  return lines;
}
