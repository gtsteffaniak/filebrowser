import type { LocationQueryValue } from "vue-router";
import i18n from "@/i18n/index.ts";
import type {
  ActivityEntry,
  ActivityEventType,
  ActivityFieldChange,
  ActivityOptionalRowKey,
  ActivityRowsState,
  ActivitySplitBy,
  ActivityViewType,
} from "@/types/activity.ts";

const t = i18n.global.t.bind(i18n.global);

export interface ActivityDetailRow {
  id: string;
  label: string;
  value: string;
}

export interface ActivityDetailBadge {
  id: string;
  text: string;
}

const EVENT_LABELS: Record<ActivityEventType, () => string> = {
  download: () => t("general.download"),
  move: () => t("general.move"),
  copy: () => t("general.copy"),
  rename: () => t("general.rename"),
  upload: () => t("general.upload"),
  fileModify: () => t("tools.activityViewer.eventFileModify"),
  delete: () => t("general.delete"),
  login: () => t("general.login"),
  logout: () => t("general.logout"),
  signup: () => t("general.signup"),
  archive: () => t("prompts.archive"),
  unarchive: () => t("prompts.unarchive"),
  duplicateFinder: () => t("tools.duplicateFinder.name"),
  bulkDelete: () => t("tools.activityViewer.eventBulkDelete"),
  shareCreate: () => t("tools.activityViewer.eventShareCreate"),
  shareUpdate: () => t("tools.activityViewer.eventShareUpdate"),
  shareDelete: () => t("tools.activityViewer.eventShareDelete"),
  userCreate: () => t("tools.activityViewer.eventUserCreate"),
  userUpdate: () => t("tools.activityViewer.eventUserUpdate"),
  userDelete: () => t("tools.activityViewer.eventUserDelete"),
  accessCreate: () => t("tools.activityViewer.eventAccessCreate"),
  accessUpdate: () => t("tools.activityViewer.eventAccessUpdate"),
  accessDelete: () => t("tools.activityViewer.eventAccessDelete"),
  quotaCreate: () => t("general.create"),
  quotaUpdate: () => t("general.update"),
  quotaDelete: () => t("general.delete"),
  tokenCreate: () => t("tools.activityViewer.eventTokenCreate"),
  tokenDelete: () => t("tools.activityViewer.eventTokenDelete"),
  passkeyRegister: () => t("tools.activityViewer.passkeyRegister"),
  passkeyDelete: () => t("tools.activityViewer.passkeyDelete"),
};

/** Label for an activity event type. Unknown types from a newer backend are shown as is */
export function activityEventLabel(eventType: ActivityEventType): string {
  return Object.hasOwn(EVENT_LABELS, eventType) ? EVENT_LABELS[eventType]() : eventType;
}

const DELETE_EVENT_TYPES = new Set<ActivityEventType>([
  "delete",
  "bulkDelete",
  "shareDelete",
  "userDelete",
  "accessDelete",
  "quotaDelete",
]);

const CREATE_EVENT_TYPES = new Set<ActivityEventType>([
  "upload",
  "shareCreate",
  "userCreate",
  "accessCreate",
  "quotaCreate",
]);

const CHANGE_EVENT_TYPES = new Set<ActivityEventType>([
  "move",
  "copy",
  "rename",
  "fileModify",
  "shareUpdate",
  "userUpdate",
  "accessUpdate",
  "quotaUpdate",
  "archive",
  "unarchive",
]);

const AUTH_EVENT_TYPES = new Set<ActivityEventType>([
  "login",
  "logout",
  "signup",
  "passkeyRegister",
  "passkeyDelete",
  "tokenCreate",
  "tokenDelete",
]);

/** CSS modifier class for an activity event type badge in the table. */
export function activityEventTypeBadgeClass(eventType: ActivityEventType): string {
  if (DELETE_EVENT_TYPES.has(eventType)) {
    return "event-type-badge--delete";
  }
  if (AUTH_EVENT_TYPES.has(eventType)) {
    return "event-type-badge--auth";
  }
  if (CHANGE_EVENT_TYPES.has(eventType)) {
    return "event-type-badge--change";
  }
  if (CREATE_EVENT_TYPES.has(eventType)) {
    return "event-type-badge--create";
  }
  return "event-type-badge--default";
}

/** Chart title for grouped activity views. */
export function activityChartTitle({
  viewType,
  splitBy,
}: {
  viewType: ActivityViewType;
  splitBy: ActivitySplitBy;
}): string {
  const eventTypeSubject = t("tools.activityViewer.subjectEventType");
  const userSubject = t("general.user").toLowerCase();

  if (viewType === "pie") {
    return t("tools.activityViewer.activityBy", {
      subject: splitBy === "user" ? userSubject : eventTypeSubject,
    });
  }
  if (viewType === "summary") {
    return splitBy === "user"
      ? t("tools.activityViewer.activityTotalsBy", { subject: userSubject })
      : t("tools.activityViewer.eventTotals");
  }
  if (splitBy === "user") {
    return t("tools.activityViewer.activityOverTimeBy", { subject: userSubject });
  }
  if (splitBy === "none") {
    return t("tools.activityViewer.activityOverTime");
  }
  return t("tools.activityViewer.activityOverTimeBy", { subject: eventTypeSubject });
}

/** Toggleable activity table columns (time, username, and event type are always shown). */
export const ACTIVITY_OPTIONAL_ROW_KEYS: readonly ActivityOptionalRowKey[] = [
  "source",
  "path",
  "shareHash",
  "tokenName",
  "details",
  "ipAddress",
];

function buildRowsState(isEnabled: (key: ActivityOptionalRowKey) => boolean): ActivityRowsState {
  return {
    source: isEnabled("source"),
    path: isEnabled("path"),
    shareHash: isEnabled("shareHash"),
    tokenName: isEnabled("tokenName"),
    details: isEnabled("details"),
    ipAddress: isEnabled("ipAddress"),
  };
}

export function parseActivityRowsParam(
  rowsParam: LocationQueryValue | LocationQueryValue[] | undefined,
): ActivityRowsState {
  if (!rowsParam) {
    return defaultActivityOptionalRows();
  }
  const enabled = new Set(String(rowsParam).split(",").map((part) => part.trim()));
  return buildRowsState((key) => enabled.has(key));
}

export function formatActivityRowsParam(rowsState: ActivityRowsState): string {
  return optionalColumnsFromRowsState(rowsState).join(",");
}

/** Default toggle state: all optional table columns visible. */
export function defaultActivityOptionalRows(): ActivityRowsState {
  return buildRowsState(() => true);
}

export function optionalColumnsFromRowsState(rowsState: ActivityRowsState): ActivityOptionalRowKey[] {
  return ACTIVITY_OPTIONAL_ROW_KEYS.filter((key) => rowsState[key]);
}

export function rowsStateFromOptionalColumns(columns: readonly ActivityOptionalRowKey[]): ActivityRowsState {
  return buildRowsState((key) => columns.includes(key));
}

export function allOptionalColumnsSelected(columns: readonly ActivityOptionalRowKey[]): boolean {
  return ACTIVITY_OPTIONAL_ROW_KEYS.every((key) => columns.includes(key));
}

export function formatOptionalColumnsParam(columns: readonly ActivityOptionalRowKey[]): string {
  if (allOptionalColumnsSelected(columns)) {
    return "";
  }
  return ACTIVITY_OPTIONAL_ROW_KEYS.filter((key) => columns.includes(key)).join(",");
}

export function activityRowSource(row: ActivityEntry): string {
  return row.source || row.details?.source || "";
}

export function activityRowPath(row: ActivityEntry): string {
  return row.path || row.details?.path || "";
}

/** Normalize API rows so first-class fields are populated for table display and sorting. */
export function normalizeActivityTableRow(row: ActivityEntry): ActivityEntry {
  return {
    ...row,
    source: activityRowSource(row),
    path: activityRowPath(row),
    shareHash: row.shareHash || "",
    tokenName: row.tokenName || "",
    authMethod: row.authMethod || "",
  };
}

/** Human-readable token label for the activity table. */
export function activityTokenDisplay({ tokenName, authMethod }: ActivityEntry): string {
  const isWebToken = authMethod === "webToken";
  if (!tokenName) {
    return isWebToken ? t("tools.activityViewer.webSession") : "";
  }
  if (isWebToken && tokenName.startsWith("WEB_TOKEN_")) {
    return t("tools.activityViewer.webSessionNamed", { name: tokenName.slice("WEB_TOKEN_".length) });
  }
  return tokenName;
}

function formatActivityFieldChange({ from, to }: ActivityFieldChange, eventType: ActivityEventType): string {
  if (eventType === "accessCreate" || eventType === "accessDelete"
    || eventType === "quotaCreate" || eventType === "quotaDelete") {
    return to || "—";
  }
  return from || to ? `${from || "—"} → ${to || "—"}` : "—";
}

/** Changes worth showing: named fields, never password hashes */
function visibleChanges(row: ActivityEntry): ActivityFieldChange[] {
  return row.details?.changes?.filter(({ field }) => field && field !== "hash") ?? [];
}

/** Build label/value rows for activity detail tooltips (admin). */
export function buildActivityDetailRows(row: ActivityEntry | null | undefined): ActivityDetailRow[] {
  if (!row) return [];

  const d = row.details ?? {};
  const rows: ActivityDetailRow[] = [];

  if (d.targetUsername) {
    rows.push({
      id: "targetUser",
      label: t("general.user"),
      value: d.targetUsername,
    });
  }

  if (d.scopes?.length) {
    const scopeLines = d.scopes.map((s) => {
      const source = s.source || "";
      const path = s.path || "/";
      return path && path !== "/" ? `${source}: ${path}` : source;
    });
    rows.push({
      id: "scopes",
      label: t("general.sources"),
      value: scopeLines.join("\n"),
    });
  }

  for (const change of visibleChanges(row)) {
    rows.push({
      id: `change-${change.field}`,
      label: change.field,
      value: formatActivityFieldChange(change, row.eventType),
    });
  }

  if (d.affectedTokenName) {
    rows.push({
      id: "affectedToken",
      label: t("tools.activityViewer.affectedToken"),
      value: d.affectedTokenName,
    });
  }

  if (d.loginMethod) {
    rows.push({ id: "loginMethod", label: t("settings.loginMethod"), value: d.loginMethod });
  }
  if (d.passkeyName) {
    rows.push({ id: "passkey", label: t("profileSettings.passkeyDefaultName"), value: d.passkeyName });
  }
  if (d.cached) {
    rows.push({ id: "cached", label: t("tools.activityViewer.cachedResult"), value: t("general.yes") });
  }

  const paths = d.paths ?? [];
  if (paths.length > 1) {
    rows.push({
      id: "paths",
      label: t("general.paths"),
      value: paths.join("\n"),
    });
  }

  if (d.targetPath || row.targetPath) {
    rows.push({
      id: "targetPath",
      label: t("general.path"),
      value: d.targetPath || row.targetPath || "",
    });
  }
  if (d.fileCount && d.fileCount > 1 && paths.length <= 1) {
    rows.push({ id: "fileCount", label: t("general.files"), value: String(d.fileCount) });
  }
  if (d.bytes && d.bytes > 0) {
    rows.push({ id: "bytes", label: t("general.size"), value: String(d.bytes) });
  }
  if (d.durationMs && d.durationMs > 0) {
    rows.push({
      id: "durationMs",
      label: t("files.duration"),
      value: `${d.durationMs} ms`,
    });
  }
  if (d.error) {
    rows.push({ id: "error", label: t("general.error"), value: d.error });
  }

  return rows;
}

/** Compact badges for the table details column (admin). */
export function buildActivityDetailBadges(row: ActivityEntry | null | undefined): ActivityDetailBadge[] {
  if (!row) return [];

  const d = row.details ?? {};
  const badges: ActivityDetailBadge[] = [];

  if (d.targetUsername) {
    badges.push({ id: "targetUser", text: d.targetUsername });
  }
  if (d.affectedTokenName) {
    badges.push({ id: "affectedToken", text: d.affectedTokenName });
  }
  if (d.loginMethod) {
    badges.push({ id: "loginMethod", text: d.loginMethod });
  }
  if (d.passkeyName) {
    badges.push({ id: "passkey", text: d.passkeyName });
  }

  for (const change of visibleChanges(row)) {
    badges.push({
      id: `change-${change.field}`,
      text: `${change.field}: ${formatActivityFieldChange(change, row.eventType)}`,
    });
  }

  const paths = d.paths ?? [];
  if (paths.length > 1) {
    badges.push({
      id: "paths",
      text: `${paths.length} paths`,
    });
  }

  if (d.targetPath) {
    badges.push({ id: "target", text: d.targetPath });
  }

  return badges;
}

export function hasActivityDetails(row: ActivityEntry | null | undefined): boolean {
  return buildActivityDetailRows(row).length > 0;
}
