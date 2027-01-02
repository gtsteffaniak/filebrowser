/**
 * Safe property access helpers for plain objects (prototype-pollution / injection-sink safe).
 */

type Key = string | number;
/** A property read from an object whose shape isn't known. Narrow it before use. */
export type PropertyValue = object | string | number | boolean | null | undefined;
/** Anything can be passed as a key: whatever isn't a string or number reads as missing. */
type MaybeKey = PropertyValue;

function normalizeKey(key: MaybeKey): string | null {
  if (typeof key === "string" || typeof key === "number") {
    return String(key);
  }
  return null;
}

export function getObjectProperty<T>(obj: readonly T[] | null | undefined, key: MaybeKey): T | undefined;
export function getObjectProperty<T>(obj: Record<Key, T> | null | undefined, key: MaybeKey): T | undefined;
export function getObjectProperty<O extends object, K extends keyof O>(
  obj: O | null | undefined,
  key: K,
): O[K] | undefined;
export function getObjectProperty(obj: object | null | undefined, key: MaybeKey): PropertyValue;
export function getObjectProperty(obj: object | null | undefined, key: MaybeKey): PropertyValue {
  const prop = normalizeKey(key);
  if (obj === null || obj === undefined || prop === null || !Object.hasOwn(obj, prop)) {
    return undefined;
  }
  return (obj as Record<string, PropertyValue>)[prop];
}

export function setObjectProperty<T>(
  obj: Record<Key, T> | null | undefined,
  key: MaybeKey,
  value: T,
): Record<string, T> {
  const prop = normalizeKey(key);
  if (prop === null) {
    return { ...(obj ?? {}) };
  }
  return { ...(obj ?? {}), [prop]: value };
}

export function omitObjectProperty<T>(
  obj: Record<Key, T> | null | undefined,
  key: MaybeKey,
): Record<string, T> {
  const prop = normalizeKey(key);
  if (obj === null || obj === undefined || prop === null || !Object.hasOwn(obj, prop)) {
    return { ...(obj ?? {}) };
  }
  return Object.fromEntries(Object.entries(obj).filter(([entryKey]) => entryKey !== prop));
}

export function getNestedProperty(
  obj: object | null | undefined,
  outerKey: MaybeKey,
  innerKey: MaybeKey,
): PropertyValue {
  const outer = getObjectProperty(obj, outerKey);
  return typeof outer === "object" ? getObjectProperty(outer, innerKey) : undefined;
}
