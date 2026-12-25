import type { LyricLine, LyricWord } from "../lyrics.ts";
import { INLINE_TAG_RE, parseTimestamp } from "./helpers.ts";
import { isMetadataTag } from "./metadata.ts";

function matchLrcTags(line: string): { timestamps: number[]; text: string } | null {
  let rest = line;
  const timestamps: number[] = [];
  while (rest.startsWith("[")) {
    const end = rest.indexOf("]");
    if (end === -1) break;
    const timestamp = parseTimestamp(rest.slice(1, end));
    if (timestamp === null) break;
    timestamps.push(timestamp);
    rest = rest.slice(end + 1);
  }
  if (!timestamps.length) return null;
  return { timestamps, text: rest };
}

export function parseLrc(raw: string): LyricLine[] {
  const lines: LyricLine[] = [];
  for (const rawLine of raw.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;
    if (isMetadataTag(line)) continue;
    const tag = matchLrcTags(line);
    if (!tag) {
      lines.push({ text: line.replace(INLINE_TAG_RE, "").trim(), timestamp: 0, untimed: true });
      continue;
    }
    const text = tag.text.replace(INLINE_TAG_RE, "").trim();
    for (const timestamp of tag.timestamps) {
      lines.push({ text, timestamp });
    }
  }
  return lines;
}

function splitWordTags(text: string): { text: string; timestamp: number | null }[] {
  const segments = text.split("<");
  const words: { text: string; timestamp: number | null }[] = [];
  const leading = segments.shift();
  if (leading?.trim()) {
    words.push({ text: leading, timestamp: null });
  }
  for (const seg of segments) {
    const end = seg.indexOf(">");
    if (end === -1) continue;
    const timestamp = parseTimestamp(seg.slice(0, end));
    if (timestamp === null) continue;
    words.push({ text: seg.slice(end + 1), timestamp });
  }
  return words;
}

export function parseElrc(raw: string): LyricLine[] {
  const lines: LyricLine[] = [];
  for (const rawLine of raw.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line) continue;
    if (isMetadataTag(line)) continue;
    const tag = matchLrcTags(line);
    if (!tag) {
      lines.push({ text: line.replace(INLINE_TAG_RE, "").trim(), timestamp: 0, untimed: true, words: [] });
      continue;
    }
    const rawWords = splitWordTags(tag.text);
    const text = rawWords.map((word) => word.text).join("").replace(/\s+/g, " ").trim();
    const words: LyricWord[] = rawWords
      .filter((word): word is { text: string; timestamp: number } => word.timestamp !== null && !!word.text)
      .map((word) => ({ ...word, text: word.text.replace(/\s+/g, " ") }));
    const first = tag.timestamps.reduce((min, timestamp) => Math.min(min, timestamp));
    for (const timestamp of tag.timestamps) {
      lines.push({ text, timestamp, words: timestamp === first ? words : [] });
    }
  }
  return lines;
}
