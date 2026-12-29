/** Mirrors the API in backend/internal/database/activity */

export type ActivityEventType =
  | "download"
  | "move"
  | "copy"
  | "rename"
  | "upload"
  | "fileModify"
  | "delete"
  | "bulkDelete"
  | "archive"
  | "unarchive"
  | "shareCreate"
  | "shareUpdate"
  | "shareDelete"
  | "userCreate"
  | "userUpdate"
  | "userDelete"
  | "accessCreate"
  | "accessUpdate"
  | "accessDelete"
  | "quotaCreate"
  | "quotaUpdate"
  | "quotaDelete"
  | "login"
  | "logout"
  | "signup"
  | "passkeyRegister"
  | "passkeyDelete"
  | "tokenCreate"
  | "tokenDelete"
  | "duplicateFinder";

export interface ActivityFieldChange {
  field: string;
  from?: string;
  to: string;
}

export interface ActivityScopeDetail {
  source: string;
  path: string;
}

export interface ActivityDetails {
  targetUsername?: string;
  source?: string;
  path?: string;
  targetPath?: string;
  scopes?: ActivityScopeDetail[];
  affectedTokenName?: string;
  loginMethod?: string;
  passkeyName?: string;
  updatedFields?: string[];
  changes?: ActivityFieldChange[];
  cached?: boolean;
  fileCount?: number;
  paths?: string[];
  truncated?: boolean;
  bytes?: number;
  durationMs?: number;
  error?: string;
}

export interface ActivityEntry {
  id: number;
  createdAt: number;
  username: string;
  eventType: ActivityEventType;
  source?: string;
  path?: string;
  targetPath?: string;
  shareHash?: string;
  tokenName?: string;
  authMethod?: string;
  ipAddress?: string;
  details?: ActivityDetails;
}

export interface ActivityStatsBucket {
  bucket: number;
  seriesKey: string;
  seriesLabel?: string;
  count: number;
  eventType?: string;
}

export type ActivityChartInterval = "minute" | "hour" | "day";
export type ActivityViewType = "table" | "chart" | "line" | "pie" | "summary";
export type ActivitySplitBy = "eventType" | "user" | "none";
export type ActivityScope = "all" | "files" | "access" | "quotas" | "shares";

export type ActivityViewerQuery = {
  scope?: ActivityScope;
  eventType?: string;
  source?: string;
  path?: string;
  shareHash?: string;
  username?: string;
  view?: ActivityViewType;
};

export type ActivityOptionalRowKey =
  | "source"
  | "path"
  | "shareHash"
  | "tokenName"
  | "details"
  | "ipAddress";

export type ActivityRowsState = Record<ActivityOptionalRowKey, boolean>;
