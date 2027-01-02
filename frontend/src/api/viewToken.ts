import { getters, state } from "@/store/index.ts";
import type { ViewRequest, ViewToken } from "@/types/viewToken.ts";
import { getApiPath, getPublicApiPath, type QueryParams } from "@/utils/files/url.ts";
import {
  VIEW_REFRESH_BEFORE_MS,
  msUntilRefresh,
  shouldRefreshBeforeExpiry,
} from "@/utils/users/auth.ts";

let activeScope = "";
let refreshTimer: ReturnType<typeof setTimeout> | null = null;

/** Stable key for the current preview request (source, share, path). */
export function requestViewIdentity(req: ViewRequest | null | undefined): string {
  if (!req) {
    return "";
  }
  const shareHash = getters.isShare() ? (state.shareInfo?.hash ?? "") : "";
  return JSON.stringify([req.source ?? "", shareHash, req.path ?? ""]);
}

/** View token attached to the current request object, if any. */
export function getRequestViewToken(req: ViewRequest | null | undefined): string | undefined {
  return req?.viewToken;
}

function viewGrantScope(source: string | undefined): string {
  if (getters.isShare()) {
    return state.shareInfo?.hash || "";
  }
  return source || "";
}

function cacheKeyForScope(scope: string): string {
  return scope ? `viewToken:${scope}` : "";
}

function readCacheForScope(scope: string): ViewToken | null {
  const key = cacheKeyForScope(scope);
  if (!key) {
    return null;
  }
  try {
    const raw = sessionStorage.getItem(key);
    if (!raw) {
      return null;
    }
    const parsed = JSON.parse(raw) as Partial<ViewToken> | null;
    if (!parsed?.viewToken || !parsed.expiresAt) {
      return null;
    }
    return { viewToken: parsed.viewToken, expiresAt: parsed.expiresAt };
  } catch {
    return null;
  }
}

function writeCacheForScope(scope: string, { viewToken, expiresAt }: ViewToken): void {
  const key = cacheKeyForScope(scope);
  if (!key) {
    return;
  }
  try {
    sessionStorage.setItem(
      key,
      JSON.stringify({ viewToken, expiresAt }),
    );
  } catch {
    // QuotaExceededError / SecurityError - caching is best-effort only.
  }
}

function clearCacheForScope(scope: string): void {
  try {
    sessionStorage.removeItem(cacheKeyForScope(scope));
  } catch {
    // ignore storage failures
  }
}

function viewTokenApiPath(source: string | undefined, existingToken: string | undefined): string {
  const params: QueryParams = {};
  if (existingToken) {
    params.viewToken = existingToken;
  }
  if (getters.isShare()) {
    params.hash = state.shareInfo?.hash;
    params.token = state.shareInfo?.token;
    return getPublicApiPath("resources/view-token", params);
  }
  params.source = source;
  return getApiPath("resources/view-token", params);
}

function scheduleViewGrantRefresh(source: string | undefined, scope: string): void {
  if (!scope || scope !== activeScope) {
    return;
  }
  const cached = readCacheForScope(scope);
  if (!cached?.expiresAt) {
    return;
  }
  // Same pattern as session keep-alive: refresh before expiry, not on request headers.
  const delay = msUntilRefresh(cached.expiresAt, VIEW_REFRESH_BEFORE_MS);
  if (refreshTimer) {
    clearTimeout(refreshTimer);
  }
  refreshTimer = setTimeout(() => {
    refreshTimer = null;
    if (scope !== activeScope) {
      return;
    }
    refreshViewToken(source, getCachedViewToken(source), scope).catch(() => {});
  }, delay);
}

export function setActiveViewGrantScope(source: string | undefined): void {
  const scope = viewGrantScope(source);
  if (refreshTimer) {
    clearTimeout(refreshTimer);
    refreshTimer = null;
  }
  activeScope = scope;
  if (scope) {
    scheduleViewGrantRefresh(source, scope);
  }
}

export function getCachedViewToken(source: string | undefined): string | undefined {
  const scope = viewGrantScope(source);
  const cached = readCacheForScope(scope);
  if (!cached) {
    return undefined;
  }
  if (cached.expiresAt * 1000 <= Date.now()) {
    clearCacheForScope(scope);
    return undefined;
  }
  return cached.viewToken;
}

export function rememberViewToken(source: string | undefined, viewToken: string, expiresAt: number): void {
  const scope = viewGrantScope(source);
  if (!scope || !viewToken || !expiresAt) {
    return;
  }
  writeCacheForScope(scope, { viewToken, expiresAt });
  if (scope === activeScope) {
    scheduleViewGrantRefresh(source, scope);
  }
}

export async function refreshViewToken(
  source: string | undefined,
  existingToken?: string,
  requestScope?: string,
): Promise<ViewToken> {
  const scope = requestScope ?? viewGrantScope(source);
  const url = viewTokenApiPath(source, existingToken);
  const res = await fetch(url, {
    method: "POST",
    credentials: "same-origin",
    headers: {
      sessionId: state.sessionId,
    },
  });
  if (!res.ok) {
    if (res.status === 403 || res.status === 401) {
      clearCacheForScope(scope);
    }
    throw new Error(await res.text());
  }
  const data: ViewToken = await res.json();
  if (scope !== activeScope) {
    return data;
  }
  writeCacheForScope(scope, data);
  scheduleViewGrantRefresh(source, scope);
  return data;
}

export async function ensureViewToken(source: string | undefined): Promise<string> {
  const scope = viewGrantScope(source);
  const cached = readCacheForScope(scope);
  if (
    cached?.viewToken &&
    !shouldRefreshBeforeExpiry(cached.expiresAt, VIEW_REFRESH_BEFORE_MS)
  ) {
    return cached.viewToken;
  }
  const data = await refreshViewToken(source, cached?.viewToken, scope);
  return data.viewToken;
}
