import { router } from "@/router/index.ts";
import { getters, mutations, state } from "@/store/index.ts";
import type { StoreState } from "@/store/types.ts";
import { globalVars } from "@/utils/config/constants.ts";

type ParamValue = string | number | boolean | null | undefined;
/** An array value repeats its parameter, eg: file=a&file=b */
export type QueryParams = Record<string, ParamValue | ParamValue[]>;

export interface ItemLocation {
  source?: string;
  path?: string;
}

type StoredHistoryItem = StoreState["previousHistoryItem"];
/** Callers may pass an empty object just to create a history entry */
export type HistoryItem = Partial<NonNullable<StoredHistoryItem>>;

export default {
  pathsMatch,
  isSameItem,
  removeTrailingSlash,
  removeLeadingSlash,
  removeLastDir,
  getParentDir,
  encodePath,
  removePrefix,
  getApiPath,
  extractSourceFromPath,
  base64Encode,
  joinPath,
  goToItem,
  buildItemUrl,
  encodedPath,
  trimSlashes,
  getPublicApiPath,
  resolveRelativePath,
};

export function removeLastDir(url = ""): string {
  const arr = url.split("/");
  if (arr.pop() === "") {
    arr.pop();
  }

  return arr.join("/");
}

export function getParentDir(path: string | null | undefined): string {
  if (!path || path === "/") {
    return "/";
  }
  return removeLastDir(path) || "/";
}

export function encodePath(str = ""): string {
  return str.split("/").map((part) => encodeURIComponent(part)).join("/");
}

export function pathsMatch(url1: string | null | undefined, url2: string | null | undefined): boolean {
  if (typeof url1 !== "string" || typeof url2 !== "string") {
    return false;
  }
  return removeTrailingSlash(url1) === removeTrailingSlash(url2);
}

export function isSameItem(a: ItemLocation | null | undefined, b: ItemLocation | null | undefined): boolean {
  return a?.source === b?.source && pathsMatch(a?.path, b?.path);
}

export function removePrefix(path: string | undefined, prefix = ""): string {
  if (path === undefined) {
    return "";
  }
  const relative = removeLeadingSlash(path);
  const trimmed = prefix === "" ? "" : trimSlashes(prefix);
  const rest = relative.startsWith(trimmed) ? relative.slice(trimmed.length) : relative;
  return rest.startsWith("/") ? rest : `/${rest}`;
}

/** Builds an API path, skipping empty parameters */
export function getApiPath(path: string, params: QueryParams = {}, skipEncode = false, isPublic = false): string {
  const prefix = isPublic ? "public/api/" : "api/";
  const apiPath = `${globalVars.baseURL}${prefix}${removeLeadingSlash(path)}`;
  const encode = (part: string | number | boolean) => (skipEncode ? String(part) : encodeURIComponent(part));

  const query = Object.entries(params).flatMap(([key, value]) => {
    if (value === undefined || value === null || value === "") {
      return [];
    }
    const values = Array.isArray(value) ? value : [value];
    return values.map((v) => `${encode(key)}=${encode(String(v))}`);
  });

  return query.length > 0 ? `${apiPath}?${query.join("&")}` : apiPath;
}

/** Relative public API path, so it can be used behind a proxy. */
export function getPublicApiPath(path: string, params: QueryParams = {}, skipEncode = false): string {
  return getApiPath(path, params, skipEncode, true);
}

export function removeTrailingSlash(str = ""): string {
  if (str.endsWith('/')) {
    return str.slice(0, -1);
  }
  return str;
}

export function removeLeadingSlash(str = ""): string {
  if (str.startsWith('/')) {
    return str.slice(1);
  }
  return str;
}

export function trimSlashes(str: string): string {
  return removeLeadingSlash(removeTrailingSlash(str));
}

export function joinPath(basePath: string | null | undefined, ...segments: (string | null | undefined)[]): string {
  // Remove trailing slash from base path and leading slashes from segments
  let result = (basePath || "/").replace(/\/$/, "");
  for (const segment of segments) {
    if (segment) {
      result += `/${segment.replace(/^\/+/, '')}`;
    }
  }
  return result;
}

/** Resolve a relative or root-relative path against a base file path (POSIX-style) */
export function resolveRelativePath(baseFilePath: string | null | undefined, refPath: string): string {
  if (!baseFilePath || !refPath) {
    return refPath;
  }

  const suffixStart = refPath.search(/[?#]/);
  const cutIndex = suffixStart === -1 ? refPath.length : suffixStart;
  const pathPart = refPath.slice(0, cutIndex);
  const suffix = refPath.slice(cutIndex);

  const baseDir = getParentDir(baseFilePath);
  const combined = pathPart.startsWith("/")
    ? pathPart
    : joinPath(baseDir, pathPart);

  const parts = combined.split("/").filter(Boolean);
  const resolved: string[] = [];
  for (const part of parts) {
    if (part === "..") {
      resolved.pop();
    } else if (part !== ".") {
      resolved.push(part);
    }
  }

  return `/${resolved.join("/")}${suffix}`;
}

/** Base64 of the string's UTF-8 bytes. */
export function base64Encode(str: string): string {
  const bytes = new TextEncoder().encode(str);
  return btoa(Array.from(bytes, (byte) => String.fromCharCode(byte)).join(""));
}

// Expect route paths like /files/{source}/... or, under a subpath baseURL, /{source}/...
// knownSources: optional list of configured source names used to distinguish a source
// literally named "files" from a doubled route-prefix produced by misconfigured redirects.
export function extractSourceFromPath(url: string, knownSources: readonly string[] = []): { source: string; path: string } {
  const parts = removeTrailingSlash(url).split("/").filter(Boolean);
  let i = 0;
  if (parts.at(i) === "files") {
    i += 1;
  }
  // Only strip the extra segment when "files" is not a configured source name.
  if (parts[i] === "files" && !knownSources.includes("files") && parts.length > i + 2) {
    i += 1;
  }
  const source = parts.at(i) || "";
  const rest = parts.slice(i + 1).join("/");
  return { source, path: rest ? `/${rest}` : "/" };
}

export function buildItemUrl(
  source: string | null | undefined,
  path: string | null | undefined,
  includeBaseURL = false,
): string {
  const encodedItemPath = encodePath(removeLeadingSlash(path ?? ""));
  const urlPath = getters.isShare()
    ? `public/share/${state.shareInfo.hash}/${encodedItemPath}`
    : `files/${encodeURIComponent(source ?? "")}/${encodedItemPath}`;
  return `${includeBaseURL ? globalVars.baseURL : "/"}${urlPath}`;
}

export function buildWebDavUrl(source = "", path = ""): string {
  const encodedItemPath = encodePath(removeLeadingSlash(path));
  return `${globalVars.baseURL}dav/${encodeURIComponent(source)}/${encodedItemPath}`;
}

/** encodePath that also collapses repeated slashes */
export function encodedPath(path: string | undefined): string {
  return path === undefined ? "" : encodePath(path).replace(/\/{2,}/g, "/");
}

/**
 * Navigates to a file or folder in a source or share.
 * A `returnTo` on `previousHistoryItem` takes priority over `source` and `path`, unless `newTab` is set.
 *
 * @param source - Source name, replaced by the route's hash in a share.
 * @param path - Unencoded path.
 * @param previousHistoryItem - Omit to replace the current history entry instead of adding one.
 * @param isShare - Defaults to whether the current route is a share.
 */
export function goToItem(
  source: string | null | undefined,
  path: string | null | undefined,
  previousHistoryItem?: HistoryItem | null,
  newTab = false,
  isShare = getters.isShare(),
): void {
  if (previousHistoryItem?.returnTo && !newTab) {
    let returnTo = previousHistoryItem.returnTo;
    const search = state.searchResults;
    mutations.resetAll();
    const req = state.req;
    if (search?.focus && req) {
      // if not in search results go to its parent folder instead
      const inResults = search.items.some((i) => isSameItem(i, req));
      search.focus = inResults ? { source: req.source, path: req.path ?? "" } : undefined;
      if (!inResults) returnTo = buildItemUrl(req.source, getParentDir(req.path));
    }
    mutations.setPreviousHistoryItem(search?.focus ? (previousHistoryItem as StoredHistoryItem) : null);
    void router.push(returnTo);
    return;
  }
  const cv = getters.currentView();
  if (source === state.sources.current && path === state.req?.path && cv === "listingView") {
    return;
  }
  if (!newTab && previousHistoryItem && cv === "listingView") {
    mutations.setPreviousHistoryItem(previousHistoryItem as StoredHistoryItem);
  }
  const newPath = encodedPath(path ?? "");
  const route = isShare ? "public/share" : "files";
  // in a share, the URL is addressed by the share hash instead of a source
  const root = (isShare && getters.shareHash()) || source;
  const fullPath = `/${route}/${encodeURIComponent(root ?? "")}${newPath}`;
  if (newTab) {
    // Use absolute URL for new tab to ensure proper navigation
    const absoluteUrl = `${window.location.origin}${globalVars.baseURL}${removeLeadingSlash(fullPath)}`;
    window.open(absoluteUrl, '_blank');
    return;
  }
  mutations.resetAll();
  if (previousHistoryItem === null && !state.previousHistoryItem?.returnTo) {
    mutations.setPreviousHistoryItem(null);
  }

  if (previousHistoryItem === undefined) {
    // When undefined will not create browser history
    void router.replace({ path: fullPath });
    return;
  }
  void router.push({ path: fullPath });
}
