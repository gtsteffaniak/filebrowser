export const INLINE_TAG_RE = /<[^>]*>/g;

export function parseTimestamp(str: string): number | null {
  const cleaned = str.trim().replace(",", ".");
  const parts = cleaned.split(":");
  const secParts = (parts.pop() ?? "").split(".");
  const sec = Number(secParts[0]);
  const frac = Number((secParts[1] || "0").padEnd(3, "0").slice(0, 3));
  const min = parts.length ? Number(parts.pop()) : 0;
  const hour = parts.length ? Number(parts.pop()) : 0;
  if ([hour, min, sec, frac].some((n) => Number.isNaN(n))) return null;
  return (hour * 3600 + min * 60 + sec) * 1000 + frac;
}
