import type { LyricLine } from "../lyrics.ts";
import { INLINE_TAG_RE, parseTimestamp } from "./helpers.ts";

export function parseSrtVtt(raw: string): LyricLine[] {
  const lines: LyricLine[] = [];
  for (const block of raw.split(/\r?\n\r?\n+/)) {
    const blockLines = block.split(/\r?\n/).map((l) => l.trim()).filter(Boolean);
    const timeLine = blockLines.find((l) => l.includes("-->"));
    if (!timeLine) continue;
    const timestamp = parseTimestamp(timeLine.split("-->")[0] ?? "");
    if (timestamp === null) continue;
    const text = blockLines
      .slice(blockLines.indexOf(timeLine) + 1)
      .join(" ")
      .replace(INLINE_TAG_RE, "")
      .trim();
    if (!text) continue;
    lines.push({ text, timestamp });
  }
  return lines;
}
