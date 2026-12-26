import type { LyricLine, LyricWord } from "../lyrics.ts";
import { parseTimestamp } from "./helpers.ts";

export const TTML_METADATA_NS = "http://www.w3.org/ns/ttml#metadata";
const PARAMETER_NS = "http://www.w3.org/ns/ttml#parameter";
const UNIT_MS: Record<string, number> = { h: 3_600_000, m: 60_000, s: 1000, ms: 1 };

interface Timing {
  frameRate: number;
  subFrameRate: number;
  tickRate: number;
  relative: boolean;
}

function readRates(root: Element) {
  const param = (name: string) => root.getAttributeNS(PARAMETER_NS, name) ?? "";
  const [numerator = 1, denominator = 1] = (param("frameRateMultiplier") || "1 1").trim().split(/\s+/).map(Number);
  const baseRate = Number(param("frameRate")) || 30;
  const subFrameRate = Number(param("subFrameRate")) || 1;
  const frameRate = (baseRate * numerator) / denominator;
  const tickRate = Number(param("tickRate")) || (param("frameRate") ? frameRate * subFrameRate : 1);
  return { frameRate, subFrameRate, tickRate };
}

function parseTime(value: string | null, timing: Timing): number | null {
  if (!value) return null;
  const offset = /^(\d+(?:\.\d+)?)(h|ms|m|s|f|t)$/.exec(value.trim());
  if (offset) {
    const [, count, unit = ""] = offset;
    const unitMs = unit === "f" ? 1000 / timing.frameRate : unit === "t" ? 1000 / timing.tickRate : (UNIT_MS[unit] ?? 0);
    const time = Math.round(Number(count) * unitMs);
    return Number.isFinite(time) ? time : null;
  }
  const parts = value.trim().split(":");
  if (parts.length !== 4) return parts.length > 4 ? null : parseTimestamp(value);
  const [frame = 0, subFrame = 0] = (parts.pop() ?? "").split(".").map(Number);
  const clock = parseTimestamp(parts.join(":"));
  const frames = frame + subFrame / timing.subFrameRate;
  if (clock === null) return null;
  const time = clock + Math.round((frames * 1000) / timing.frameRate);
  return Number.isFinite(time) ? time : null;
}

function isAlternateText(element: Element): boolean {
  const roles = element.getAttributeNS(TTML_METADATA_NS, "role")?.split(/\s+/) ?? [];
  return roles.some((role) => role === "x-translation" || role === "x-roman");
}

function inAlternateText(element: Element | null): boolean {
  return !!element && (isAlternateText(element) || inAlternateText(element.parentElement));
}

// Relative if most children of any element type begin before their parent, which absolute times should not do.
function usesRelativeTimes(doc: Document, timing: Timing): boolean {
  const levels = new Map<string, { nested: number; earlier: number }>();
  const body = [...doc.documentElement.children].find((child) => child.localName === "body");
  for (const element of body?.querySelectorAll("[begin]") ?? []) {
    if (element.namespaceURI !== body?.namespaceURI || inAlternateText(element)) continue;
    const outer = parseTime(element.parentElement?.closest("[begin]")?.getAttribute("begin") ?? null, timing);
    const own = parseTime(element.getAttribute("begin"), timing);
    if (outer === null || own === null) continue;
    const level = levels.get(element.localName) ?? { nested: 0, earlier: 0 };
    level.nested++;
    if (own < outer) level.earlier++;
    levels.set(element.localName, level);
  }
  return [...levels.values()].some(({ nested, earlier }) => earlier * 2 > nested);
}

function beginOf(element: Element | null, timing: Timing): number | undefined {
  if (!element) return undefined;
  const outer = beginOf(element.parentElement, timing);
  const own = parseTime(element.getAttribute("begin"), timing);
  if (own === null) return outer;
  return timing.relative ? (outer ?? 0) + own : own;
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

function readLine(node: Node, line: LineContent, timing: Timing, wordTime?: number) {
  for (const child of node.childNodes) {
    if (child.nodeType === Node.TEXT_NODE || child.nodeType === Node.CDATA_SECTION_NODE) {
      const text = child.textContent ?? "";
      if (wordTime === undefined || !text.trim()) {
        readText(line, text);
      } else {
        line.text += text;
        line.words.push({ text, timestamp: wordTime });
      }
      continue;
    }
    if (!(child instanceof Element)) continue;
    if (child.localName === "br") {
      readText(line, " ");
      continue;
    }
    if (isAlternateText(child)) continue;
    const time = child.hasAttribute("begin") ? beginOf(child, timing) : wordTime;
    readLine(child, line, timing, time);
  }
}

export function parseTtml(raw: string): LyricLine[] {
  const doc = parseXml(raw);
  if (!doc) return [];
  const timing: Timing = { ...readRates(doc.documentElement), relative: false };
  timing.relative = usesRelativeTimes(doc, timing);
  const lines: LyricLine[] = [];
  for (const p of doc.getElementsByTagNameNS("*", "p")) {
    if (inAlternateText(p)) continue;
    const content: LineContent = { text: "", words: [] };
    readLine(p, content, timing);
    const text = content.text.replace(/\s+/g, " ").trim();
    if (!text) continue;
    const words = content.words.map((word) => ({ ...word, text: word.text.replace(/\s+/g, " ") }));
    const inherited = beginOf(p, timing);
    const useOwn = p.hasAttribute("begin") || timing.relative;
    const timestamp = useOwn ? (inherited ?? words[0]?.timestamp) : (words[0]?.timestamp ?? inherited);
    if (timestamp === undefined) lines.push({ text, timestamp: 0, untimed: true });
    else lines.push({ text, timestamp, ...(words.length && { words }) });
  }
  const timed = lines.filter((line) => !line.untimed).sort((a, b) => a.timestamp - b.timestamp);
  let next = 0;
  return lines.map((line) => (line.untimed ? line : (timed[next++] ?? line)));
}
