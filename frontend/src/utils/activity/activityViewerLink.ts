import type { ActivityEventType, ActivityViewerQuery } from "@/types/activity.ts";
import { formatActivityViewerQueryString } from "@/utils/activity/activityViewerQuery.ts";
import { globalVars } from "@/utils/config/constants.ts";
import { router } from "@/router/index.ts";


export const ACTIVITY_VIEWER_PATH = "tools/activityViewer";

export function buildActivityViewerQuery(params: ActivityViewerQuery = {}): ActivityViewerQuery {
  const { scope, eventType, source, path, shareHash, username, view } = params;
  return {
    ...(scope && scope !== "all" && { scope }),
    ...(eventType && { eventType }),
    ...(source && { source }),
    ...(path && path !== "/" && { path }),
    ...(shareHash && { shareHash }),
    ...(username && { username }),
    ...(view && view !== "table" && { view }),
  };
}

export function activityViewerUrl(params: ActivityViewerQuery = {}): string {
  const query = buildActivityViewerQuery(params);
  const base = globalVars.baseURL || "/";
  const normalizedBase = base.endsWith("/") ? base : `${base}/`;
  const path = `${normalizedBase}${ACTIVITY_VIEWER_PATH}`;
  const qs = formatActivityViewerQueryString(query);
  return qs ? `${path}?${qs}` : path;
}

/** Navigate to the activity viewer using vue-router (SPA navigation). */
export function navigateActivityViewerHref(href: string): void {
  const url = new URL(href, window.location.origin);
  let path = url.pathname;
  const base = (globalVars.baseURL || "/").replace(/\/$/, "");
  if (base && base !== "/" && path.startsWith(base)) {
    path = path.slice(base.length) || "/";
  }
  if (!path.startsWith("/")) {
    path = `/${path}`;
  }
  void router.push({
    path,
    query: Object.fromEntries(url.searchParams.entries()),
  });
}

export const ACCESS_EVENT_TYPES: readonly ActivityEventType[] = ["accessCreate", "accessUpdate", "accessDelete"];

export const QUOTA_EVENT_TYPES: readonly ActivityEventType[] = ["quotaCreate", "quotaUpdate", "quotaDelete"];

export const ACCESS_ACTIVITY_EVENT_TYPES = ACCESS_EVENT_TYPES.join(",");

export const QUOTA_ACTIVITY_EVENT_TYPES = QUOTA_EVENT_TYPES.join(",");

export const activityViewerPresets = {
  shares: () => activityViewerUrl({ scope: "shares" }),
  shareHash: (shareHash: string) => activityViewerUrl({ scope: "shares", shareHash }),
  sharePath: (source?: string, path?: string) =>
    activityViewerUrl({ scope: "shares", source, path }),
  users: () =>
    activityViewerUrl({
      eventType: "userCreate,userUpdate,userDelete",
    }),
  apiTokens: () =>
    activityViewerUrl({
      eventType: "tokenCreate,tokenDelete",
    }),
  access: (source?: string, path?: string) =>
    activityViewerUrl({
      scope: "access",
      eventType: ACCESS_ACTIVITY_EVENT_TYPES,
      source,
      path,
    }),
  quotas: (source?: string, path?: string) =>
    activityViewerUrl({
      scope: "quotas",
      eventType: QUOTA_ACTIVITY_EVENT_TYPES,
      source,
      path,
    }),
  files: (source?: string, path?: string) =>
    activityViewerUrl({
      scope: "files",
      source,
      path,
    }),
};
