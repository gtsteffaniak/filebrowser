import type { LyricLine, LyricWord } from "../lyrics.ts";
import { parseTimestamp } from "./helpers.ts";

export const TTML_METADATA_NS = "http://www.w3.org/ns/ttml#metadata";

const UNIT_MS: Record<string, number> = { h: 3_600_000, m: 60_000, s: 1000, ms: 1 };

function parseTime(value: string | null): number | null {
  if (!value) return null;
  const offset = /^(\d+(?:\.\d+)?)(h|ms|m|s)$/.exec(value.trim());
  if (offset) return Math.round(Number(offset[1]) * (UNIT_MS[offset[2] ?? ""] ?? 0));
  return value.split(":").length > 3 ? null : parseTimestamp(value);
}

export function parseXml(raw: string): Document | null {
  const doc = new DOMParser().parseFromString(raw, "application/xml");
  return doc.querySelector("parsererror") ? null : doc;
}

interface LineContent {
  text: string;
  words: LyricWord[];
}

function readText(line: LineContent, text: string) {
  line.text += text;
  const previous = line.words.at(-1);
  if (previous) previous.text += text;
}

function readLine(node: Node, line: LineContent) {
  for (const child of node.childNodes) {
    if (child.nodeType === Node.TEXT_NODE || child.nodeType === Node.CDATA_SECTION_NODE) {
      readText(line, child.textContent ?? "");
      continue;
    }
    if (!(child instanceof Element)) continue;
    if (child.localName === "br") {
      readText(line, " ");
      continue;
    }
    const role = child.getAttributeNS(TTML_METADATA_NS, "role");
    if (role === "x-translation" || role === "x-roman") continue;
    const timestamp = parseTime(child.getAttribute("begin"));
    if (timestamp !== null && !child.firstElementChild) {
      const text = child.textContent ?? "";
      line.text += text;
      line.words.push({ text, timestamp });
    } else {
      readLine(child, line);
    }
  }
}

export function parseTtml(raw: string): LyricLine[] {
  const doc = parseXml(raw);
  if (!doc) return [];
  const lines: LyricLine[] = [];
  for (const p of doc.getElementsByTagNameNS("*", "p")) {
    const content: LineContent = { text: "", words: [] };
    readLine(p, content);
    const text = content.text.replace(/\s+/g, " ").trim();
    if (!text) continue;
    const words = content.words.map((word) => ({ ...word, text: word.text.replace(/\s+/g, " ") }));
    const timestamp = parseTime(p.getAttribute("begin")) ?? words[0]?.timestamp;
    if (timestamp === undefined) lines.push({ text, timestamp: 0, untimed: true });
    else lines.push({ text, timestamp, ...(words.length && { words }) });
  }
  return lines;
}
