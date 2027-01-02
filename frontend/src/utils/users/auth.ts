import { getters, mutations, state } from "@/store/index.ts";
import { globalVars } from "@/utils/config/constants.ts";
import { getApiPath } from "@/utils/files/url.ts";
import { sanitizeLogoutDestination, sanitizePostLoginRedirect } from "@/utils/users/safeRedirect.ts";

/** Session JWT: renew when within 30 minutes of expiry (former X-Renew-Token threshold). */
export const SESSION_REFRESH_BEFORE_MS = 30 * 60 * 1000;

/** View grants: refresh when within 10 minutes of expiry. */
export const VIEW_REFRESH_BEFORE_MS = 10 * 60 * 1000;

const KEEP_ALIVE_INTERVAL_MS = 60 * 1000;

/** An API error carrying the response status */
type HttpError = Error & { status?: number };

let keepAliveTimer: ReturnType<typeof setInterval> | null = null;
let renewInFlight: Promise<void> | null = null;
let sessionExpiresAt: number | null = null;

function decodeJwtExp(token: string): number | null {
  if (!token) {
    return null;
  }
  const encoded = token.split(".")[1];
  if (encoded === undefined) {
    return null;
  }
  try {
    const padded = encoded.replace(/-/g, "+").replace(/_/g, "/");
    const padLength = (4 - (padded.length % 4)) % 4;
    const payload = JSON.parse(atob(padded + "=".repeat(padLength))) as { exp?: number };
    return typeof payload.exp === "number" ? payload.exp : null;
  } catch {
    return null;
  }
}

/** Milliseconds until a refresh should run (0 = refresh now). `expiresAtSeconds` is a Unix time. */
export function msUntilRefresh(expiresAtSeconds: number | null | undefined, refreshBeforeMs: number): number {
  if (expiresAtSeconds === null || expiresAtSeconds === undefined || !Number.isFinite(expiresAtSeconds)) {
    return 0;
  }
  return Math.max(0, expiresAtSeconds * 1000 - Date.now() - refreshBeforeMs);
}

/** True when the token should be refreshed now */
export function shouldRefreshBeforeExpiry(
  expiresAtSeconds: number | null | undefined,
  refreshBeforeMs: number,
): boolean {
  return msUntilRefresh(expiresAtSeconds, refreshBeforeMs) === 0;
}

/** Unix `exp` tracked from the last successful renew response, or null if unknown. */
export function getSessionJwtExpiresAt(): number | null {
  return sessionExpiresAt;
}

export async function validateLogin(isPublicRoute = false): Promise<void> {
  // Use direct fetch to avoid automatic logout on 401
  // Public routes (e.g. /public/share/...) use the public API base path
  const apiPath = getApiPath('users', { username: 'self' }, false, isPublicRoute);
  const res = await fetch(apiPath, {
    credentials: 'same-origin', // Ensure cookies are sent with the request
    headers: {
      "sessionId": state.sessionId,
    }
  });

  if (res.status !== 200) {
    // A 401 from the non-public self check means our session is no longer valid —
    // typically the HttpOnly JWT cookie expired. Redirect to login when the app
    // still considers the user logged in (public routes legitimately 401 for
    // anonymous share visitors).
    if (res.status === 401 && !isPublicRoute && getters.isLoggedIn()) {
      sessionExpired();
    }
    throw new Error(`{"status":${res.status},"message":"${await res.text()}"}`);
  }
  const userInfo = await res.json();
  await mutations.setCurrentUser(userInfo);
  await mutations.syncEnforcedUserDefaults();
  await mutations.syncMediaSettings();
  await mutations.syncSidebarLinkDefaultsPolicy();
  await mutations.syncToolAccessDefaultsPolicy();
  await mutations.syncShareDefaultsPolicy();
  if (!isPublicRoute) {
    await mutations.syncThemeCatalog();
    await mutations.syncAppliedTheme();
  }
  // Public share/static routes use the public API; proxy session cookie login is protected-only.
  if (state.user.loginMethod === "proxy" && !isPublicRoute) {
    const loginPath = getApiPath("auth/login")
    const loginRes = await fetch(loginPath, {
      method: "POST",
      credentials: 'same-origin', // Ensure cookies are sent and can be set
    });
    const body = await loginRes.text();
    if (loginRes.status !== 200) {
      throw new Error(body);
    }
  }
  if (!isPublicRoute) {
    startSessionKeepAlive();
  }
}

/**
 * Cookie-based session renewal. Concurrent callers share one in-flight request
 * so mid-upload 401 retries and keep-alive do not stampede /auth/renew.
 */
export function renew(): Promise<void> {
  if (renewInFlight !== null) {
    return renewInFlight;
  }
  renewInFlight = (async () => {
    // Backend reads cookie, validates, and sets new cookie
    const apiPath = getApiPath("auth/renew");
    const res = await fetch(apiPath, {
      method: "POST",
      credentials: "same-origin",
    });
    const body = await res.text();
    if (res.status === 200) {
      sessionExpiresAt = decodeJwtExp(body);
      mutations.setSession(generateRandomCode(8));
      return;
    }
    throw new Error(body);
  })().finally(() => {
    renewInFlight = null;
  });
  return renewInFlight;
}

/**
 * Renew the session JWT when it is missing or within the refresh window.
 * Concurrent callers share one in-flight renew; failures return false.
 */
export async function ensureSessionFresh(withinMs = SESSION_REFRESH_BEFORE_MS): Promise<boolean> {
  if (getters.isShare() && !getters.isLoggedIn()) {
    return false;
  }
  const exp = getSessionJwtExpiresAt();
  if (!shouldRefreshBeforeExpiry(exp, withinMs)) {
    return false;
  }
  try {
    await renew();
    return true;
  } catch (err) {
    console.warn("session keep-alive renew failed:", err);
    return false;
  }
}

export function startSessionKeepAlive(): void {
  if (globalVars.noAuth) {
    return;
  }
  if (keepAliveTimer !== null) {
    return;
  }
  void ensureSessionFresh();
  keepAliveTimer = setInterval(() => {
    void ensureSessionFresh();
  }, KEEP_ALIVE_INTERVAL_MS);
}

export function stopSessionKeepAlive(): void {
  if (keepAliveTimer !== null) {
    clearInterval(keepAliveTimer);
    keepAliveTimer = null;
  }
}

export function generateRandomCode(length: number): string {
  const charset = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789';
  let code = '';
  for (let i = 0; i < length; i++) {
    const randomIndex = Math.floor(Math.random() * charset.length);
    code += charset.charAt(randomIndex);
  }

  return code;
}

export async function logout(redirectUrl?: string): Promise<void> {
  stopSessionKeepAlive();
  try {
    const res = await fetch(getApiPath("auth/logout"), {
      method: "POST",
      credentials: 'same-origin'
    });
    if (res.ok) {
      const data = (await res.json()) as { logoutUrl?: string };
      let destination = data.logoutUrl || `${globalVars.baseURL}login`;
      if (redirectUrl) {
        destination = sanitizeLogoutDestination(redirectUrl, destination);
      }
      // Backend clears the HttpOnly session cookie.
      sessionExpiresAt = null;
      void mutations.setCurrentUser(null);
      // No need to clear state.jwt - cookie is the source of truth
      // Add a small delay to ensure cookie deletion completes before redirect
      setTimeout(() => {
        window.location.href = destination;
      }, 100);
      return; // Stop execution
    } else {
      // Handle potential errors from the API, e.g., res.status 401, 500
      console.error("Logout API call failed:", res.status, res.statusText);
    }
  } catch (e) {
    console.error("An error occurred during logout:", e);
  }
}

// Handle an authenticated request that came back 401 because the session is no
// longer valid — typically it expired while the tab was idle. Unlike logout(),
// this does NOT call the server; it clears client state and redirects to login.
export function sessionExpired(): void {
  stopSessionKeepAlive();
  sessionExpiresAt = null;
  void mutations.setCurrentUser(null);
  // Avoid a redirect loop if we're already on the login page.
  if (window.location.pathname.endsWith("/login")) {
    return;
  }
  const current = window.location.pathname + window.location.search;
  const safeRedirect = sanitizePostLoginRedirect(current, '/files/');
  window.location.href = `${globalVars.baseURL}login?redirect=${encodeURIComponent(safeRedirect)}`;
}

// Handle an error from an authenticated (non-public) request. A 401 while the
// app still considers the user logged in means the session is gone, for example
// because the browser dropped the expired auth cookie while the tab was idle, so
// redirect to login instead of showing the error. Public routes (shares) are left
// alone: they answer 401 for a share password. Returns true when it redirected.
export function handleUnauthorizedError(err: HttpError | null | undefined, isPublicRoute = false): boolean {
  if (err?.status !== 401 || isPublicRoute || !getters.isLoggedIn()) {
    return false;
  }
  sessionExpired();
  return true;
}

export async function initAuth(): Promise<void> {
  if (!getters.isShare()) {
    await validateLogin();
  }
  if (globalVars.recaptcha) {
      await new Promise<void>((resolve) => {
          const check = () => {
              if (!("grecaptcha" in window)) {
                  setTimeout(check, 100);
              } else {
                  resolve();
              }
          };
          check();
      });
  }
}
