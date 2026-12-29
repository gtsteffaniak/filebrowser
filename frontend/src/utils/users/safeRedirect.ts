import type { LocationQueryValue } from "vue-router";

/** A redirect target as it arrives, e.g. from a route query */
type RedirectTarget = LocationQueryValue | LocationQueryValue[] | undefined;

function hasUnsafeControlChars(str: string): boolean {
  for (let i = 0; i < str.length; i++) {
    const code = str.charCodeAt(i);
    if (code < 32 || code === 127) {
      return true;
    }
  }
  return false;
}

export function sanitizePostLoginRedirect(redirect: RedirectTarget, defaultPath = '/files/'): string {
  if (redirect === '' || redirect === undefined || redirect === null) {
    return defaultPath;
  }
  const path = String(redirect).trim();
  if (path.includes('://')) {
    return defaultPath;
  }
  if (!path.startsWith('/')) {
    return defaultPath;
  }
  if (path.startsWith('//') || path.startsWith('/\\')) {
    return defaultPath;
  }
  if (hasUnsafeControlChars(path)) {
    return defaultPath;
  }
  return path;
}

export function sanitizeLogoutDestination(destination: RedirectTarget, fallback: string): string {
  if (destination === '' || destination === undefined || destination === null) {
    return fallback;
  }
  const trimmed = String(destination).trim();
  if (trimmed.startsWith('/') && !trimmed.startsWith('//') && !trimmed.startsWith('/\\')) {
    if (!hasUnsafeControlChars(trimmed)) {
      return new URL(trimmed, window.location.origin).href;
    }
  }
  try {
    const resolved = new URL(trimmed, window.location.origin);
    if (resolved.origin === window.location.origin) {
      return resolved.href;
    }
  } catch {
    // fall through
  }
  return fallback;
}

function safePathHasBasePrefix(safePath: string, baseNoTrail: string): boolean {
  if (safePath === baseNoTrail) {
    return true;
  }
  if (safePath.length <= baseNoTrail.length || !safePath.startsWith(baseNoTrail)) {
    return false;
  }
  const boundary = safePath.charAt(baseNoTrail.length);
  return boundary === '/' || boundary === '?' || boundary === '#';
}

/** Absolute path for server-driven redirects (e.g. OIDC), including Http baseURL. */
export function postLoginRedirectForServer(safePath: string, baseURL = '/'): string {
  const base = baseURL || '/';
  if (base === '/') {
    return safePath;
  }
  const baseNoTrail = base.endsWith('/') ? base.slice(0, -1) : base;
  if (safePathHasBasePrefix(safePath, baseNoTrail)) {
    return safePath;
  }
  const suffix = safePath.startsWith('/') ? safePath.slice(1) : safePath;
  return base.endsWith('/') ? `${base}${suffix}` : `${base}/${suffix}`;
}

