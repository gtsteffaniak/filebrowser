/**
 * Safe property access helpers for plain objects (prototype-pollution / injection-sink safe).
 */

function normalizeKey(key) {
  if (typeof key === 'string' || typeof key === 'number') {
    return String(key);
  }
  return null;
}

/** @returns {unknown} */
export function getObjectProperty(obj, key) {
  const prop = normalizeKey(key);
  if (obj === null || obj === undefined || prop === null || !Object.hasOwn(obj, prop)) {
    return undefined;
  }
  return obj[prop];
}

/**
 * @template T
 * @param {Record<string, T> | null | undefined} obj
 * @param {string | number} key
 * @param {T} value
 * @returns {Record<string, T>}
 */
export function setObjectProperty(obj, key, value) {
  const prop = normalizeKey(key);
  if (prop === null) {
    return { ...(obj ?? {}) };
  }
  const result = { ...(obj ?? {}) };
  result[prop] = value;
  return result;
}

/**
 * @template T
 * @param {Record<string, T> | null | undefined} obj
 * @param {string | number} key
 * @returns {Record<string, T>}
 */
export function omitObjectProperty(obj, key) {
  const prop = normalizeKey(key);
  if (obj === null || obj === undefined || prop === null || !Object.hasOwn(obj, prop)) {
    return { ...(obj ?? {}) };
  }
  return Object.fromEntries(
    Object.entries(obj).filter(([entryKey]) => entryKey !== prop)
  );
}

/** @returns {unknown} */
export function getNestedProperty(obj, outerKey, innerKey) {
  const outer = getObjectProperty(obj, outerKey);
  return getObjectProperty(outer, innerKey);
}

