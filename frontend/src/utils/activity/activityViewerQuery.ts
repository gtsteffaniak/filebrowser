import type { LocationQueryValue } from "vue-router";

/**
 * Normalize an activity viewer `eventType` query value to a list of types.
 * Accepts comma-separated strings, vue-router arrays, or repeated query values.
 */
export function normalizeEventTypeQueryValue(
  raw: LocationQueryValue | LocationQueryValue[] | undefined,
): string[] {
  if (raw === undefined || raw === null) {
    return [];
  }
  if (Array.isArray(raw)) {
    return raw.flatMap((value) => normalizeEventTypeQueryValue(value));
  }
  return raw
    .split(",")
    .map((part) => part.trim())
    .filter((part) => part !== "");
}

export function formatEventTypeQueryValue(types: readonly string[]): string {
  return types.join(",");
}

export function filterEventTypesForScope(types: readonly string[], allowed: readonly string[]): string[] {
  const allowedSet = new Set(allowed);
  return types.filter((type) => allowedSet.has(type));
}

const COMMA_SEPARATED_QUERY_KEYS = new Set(["eventType", "rows"]);

/** Encode a query param value, preserving comma separators for multi-value keys. */
export function encodeActivityViewerQueryValue(key: string, value: string): string {
  if (COMMA_SEPARATED_QUERY_KEYS.has(key)) {
    return value
      .split(",")
      .map((part) => encodeURIComponent(part.trim()))
      .filter(Boolean)
      .join(",");
  }
  return encodeURIComponent(value);
}

export function formatActivityViewerQueryString(
  query: Readonly<Record<string, string | null | undefined>>,
): string {
  return Object.entries(query)
    .filter((entry): entry is [string, string] => !!entry[1])
    .map(([key, value]) => `${encodeURIComponent(key)}=${encodeActivityViewerQueryValue(key, value)}`)
    .join("&");
}
