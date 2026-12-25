import type { LyricsMeta } from "../lyrics.ts";
import { loadLyricsfile } from "./lyricsfile.ts";
import { parseXml, TTML_METADATA_NS } from "./ttml.ts";

// Lines that have brackets like [ti: Title] - unlike the timestamps that are like
// [00:12.34] (starting with digits) are treated as lyric metadata.
const META_LINE_RE = /^\[[a-z]+:[^\]]*\]$/i;

export function isMetadataTag(line: string): boolean {
  return META_LINE_RE.test(line);
}

// Extracts [ti:...] / [ar:...] metadata tags in lyrics
// Embedded lyrics are parsed as lrc, so they can carry these tags too.
function extractLrcMeta(raw: string): LyricsMeta {
  const lrcMeta: LyricsMeta = {};
  for (const rawLine of raw.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line || !isMetadataTag(line)) continue;
    const end = line.indexOf(":");
    const key = line.slice(1, end).trim().toLowerCase();
    const value = line.slice(end + 1, -1).trim();
    if (!value) continue;
    if (key === "ti") lrcMeta.title = value;
    else if (key === "ar") lrcMeta.artist = value;
  }
  return lrcMeta;
}

function extractLyricsfileMeta(raw: string): LyricsMeta {
  const { title, artist } = loadLyricsfile(raw)?.metadata ?? {};
  return {
    title: typeof title === "string" ? title : undefined,
    artist: typeof artist === "string" ? artist : undefined,
  };
}

// <ttm:title> and the names of <ttm:agent>, both optional
function extractTtmlMeta(raw: string): LyricsMeta {
  const doc = parseXml(raw);
  if (!doc) return {};
  const title = doc.getElementsByTagNameNS(TTML_METADATA_NS, "title")[0]?.textContent?.trim();
  const artists = [...doc.getElementsByTagNameNS(TTML_METADATA_NS, "agent")]
    .map((agent) => agent.getElementsByTagNameNS(TTML_METADATA_NS, "name")[0]?.textContent?.trim())
    .filter(Boolean);
  return { title, artist: artists.join(", ") || undefined };
}

export function extractMeta(raw: string, format: string): LyricsMeta {
  switch (format) {
    case "lrc":
    case "elrc":
    case "embedded":
      return extractLrcMeta(raw);
    case "yaml":
    case "yml":
      return extractLyricsfileMeta(raw);
    case "ttml":
      return extractTtmlMeta(raw);
    default:
      return {};
  }
}
