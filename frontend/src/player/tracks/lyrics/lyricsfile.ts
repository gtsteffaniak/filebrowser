// Lyricsfile (YAML): https://lrclib.net/lyricsfile
import { load } from "js-yaml";
import type { LyricLine, LyricWord } from "../lyrics.ts";

interface LyricsfileEntry {
  text?: string;
  start_ms?: number;
  words?: LyricsfileEntry[];
}

export interface Lyricsfile {
  version?: string;
  metadata?: { title?: string; artist?: string; instrumental?: boolean };
  lines?: LyricsfileEntry[];
  plain?: string;
}

/** Returns null for invalid YAML or a version other than "1.0" */
export function loadLyricsfile(raw: string): Lyricsfile | null {
  try {
    const doc = load(raw) as Lyricsfile | null | undefined;
    return doc?.version === "1.0" ? doc : null;
  } catch {
    return null;
  }
}

type TimedEntry = LyricsfileEntry & { text: string; start_ms: number };

function isTimed(entry: LyricsfileEntry | null): entry is TimedEntry {
  return typeof entry?.text === "string" && typeof entry.start_ms === "number";
}

function alignWords(line: string, words: LyricWord[]): LyricWord[] {
  const starts: number[] = [];
  let cursor = 0;
  for (const word of words) {
    const text = word.text.trim();
    const start = line.indexOf(text, cursor);
    if (start === -1) return words;
    starts.push(start);
    cursor = start + text.length;
  }
  return words.map((word, i) => ({ ...word, text: line.slice(i ? starts[i] : 0, starts[i + 1] ?? line.length) }));
}

export function parseLyricsfile(raw: string): LyricLine[] {
  const doc = loadLyricsfile(raw);
  if (!doc || doc.metadata?.instrumental) return [];

  const entries = Array.isArray(doc.lines) ? doc.lines : [];
  const synced = entries.filter(isTimed).map((entry) => {
    const line: LyricLine = { text: entry.text.trim(), timestamp: entry.start_ms };
    const words = Array.isArray(entry.words) ? entry.words.filter(isTimed) : [];
    if (words.length) {
      line.text = line.text.replace(/\s+/g, " ");
      line.words = alignWords(
        line.text,
        words.map((word) => ({ text: word.text.replace(/\s+/g, " "), timestamp: word.start_ms }))
      );
    }
    return line;
  });
  if (synced.length) return synced.sort((a, b) => a.timestamp - b.timestamp);

  if (typeof doc.plain !== "string") return [];
  return doc.plain
    .split(/\r?\n/)
    .map((text) => text.trim())
    .filter(Boolean)
    .map((text) => ({ text, timestamp: 0, untimed: true }));
}
