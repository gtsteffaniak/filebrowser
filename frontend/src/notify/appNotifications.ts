import i18n from "@/i18n/index.ts";
import { notify } from "@/notify/index.ts";
import { state } from "@/store/index.ts";
import { globalVars } from "@/utils/config/constants.ts";
import { getHumanReadableFilesize } from "@/utils/files/files.ts";
import url from "@/utils/files/url.ts";

const STORAGE_PREFIX = "appNotifications_";

export interface UploadSummary {
  id?: string | number;
  name?: string;
  path?: string;
  type?: string;
  size?: number;
}

export interface MoveCopyError {
  failed?: { message?: string }[];
  message?: string;
  code?: string;
}

type Translate = typeof i18n.global.t;

function storageKey(): string {
  const username = state.user?.username;
  if (!username || username === "anonymous") {
    return `${STORAGE_PREFIX}anonymous`;
  }
  return `${STORAGE_PREFIX}${url.base64Encode(username)}`;
}

export function isNotificationSupported(): boolean {
  return typeof window !== "undefined" && "Notification" in window;
}

export function getNotificationPermission(): NotificationPermission | "unsupported" {
  if (!isNotificationSupported()) {
    return "unsupported";
  }
  return Notification.permission;
}

export async function requestNotificationPermission(): Promise<NotificationPermission> {
  if (!isNotificationSupported()) {
    return "denied";
  }
  if (Notification.permission !== "default") {
    return Notification.permission;
  }
  return Notification.requestPermission();
}

export function isAppNotificationsEnabled(): boolean {
  try {
    return localStorage.getItem(storageKey()) === "true";
  } catch {
    return false;
  }
}

export function setAppNotificationsEnabled(enabled: boolean): void {
  try {
    localStorage.setItem(storageKey(), String(enabled));
  } catch {
    // ignore
  }
}

function notificationIcon(): string {
  const base = globalVars.baseURL || "/";
  const normalizedBase = base.endsWith("/") ? base : `${base}/`;
  return new URL(`${normalizedBase}public/static/icons/pwa-icon-192.png`, window.location.origin).toString();
}

export function formatNotificationCount(count: number): string {
  const title = i18n.global.t("notifications.title");
  return `${count} ${title.toLowerCase()}`;
}

function shouldNotify(): boolean {
  return (
    isNotificationSupported() &&
    Notification.permission === "granted" &&
    document.hidden &&
    isAppNotificationsEnabled()
  );
}

function showNotification(title: string, body: string, tag: string): void {
  if (!shouldNotify()) {
    return;
  }
  try {
    new Notification(title, {
      body,
      icon: notificationIcon(),
      tag,
    });
  } catch {
    // insecure context or blocked notifications
  }
}

export function notifyUploadComplete(upload: UploadSummary): void {
  const t = i18n.global.t;
  const name = upload.name || upload.path?.split("/").pop() || t("general.file");
  const body =
    upload.type === "directory" || !upload.size ? name : `${name} (${getHumanReadableFilesize(upload.size)})`;
  showNotification(
    t("notifications.uploadTitle"),
    body,
    `upload-${upload.id ?? name}`
  );
}

export function notifyUploadError(name?: string, errorDetails?: string): void {
  const t = i18n.global.t;
  const fileName = name || t("general.file");
  const error = errorDetails || t("prompts.operationFailed");
  showNotification(
    t("notifications.uploadFailedTitle"),
    `${fileName}: ${error}`,
    `upload-error-${name}`
  );
}

export function notifyDownloadComplete(name: string, size = 0): void {
  const t = i18n.global.t;
  const body =
    size > 0 ? `${name} (${getHumanReadableFilesize(size)})` : name;
  showNotification(
    t("notifications.downloadTitle"),
    body,
    `download-${name}`
  );
}

export function notifyDownloadError(name?: string, errorDetails?: string): void {
  const t = i18n.global.t;
  const fileName = name || t("general.file");
  const error = errorDetails || t("prompts.operationFailed");
  showNotification(
    t("notifications.downloadFailedTitle"),
    `${fileName}: ${error}`,
    `download-error-${name}`
  );
}

export function notifyMoveCopyComplete(operation: "move" | "copy", itemCount: number): void {
  const t = i18n.global.t;
  const title = operation === "move" ? t("notifications.moveTitle") : t("notifications.copyTitle");
  showNotification(title, `${itemCount} ${title.toLowerCase()}`, `${operation}-done`);
}

export function notifyOperationError(message?: string): void {
  const t = i18n.global.t;
  showNotification(
    t("notifications.operationFailedTitle"),
    message || t("prompts.operationFailed"),
    "operation-error"
  );
}

/** Extracts a user-facing message from a move/copy API error */
export function extractMoveCopyErrorMessage(
  error: MoveCopyError | string | null | undefined,
  fallback?: string,
): string {
  const t = i18n.global.t;
  const defaultFallback = fallback || t("prompts.operationFailed");

  if (!error) {
    return defaultFallback;
  }
  if (typeof error === "string") {
    return error.trim() ? error : defaultFallback;
  }

  const combined = (error.failed ?? [])
    .map((item) => item?.message)
    .filter(Boolean)
    .join("; ");
  if (combined) {
    return mapQuotaErrorMessage(combined, t) || combined;
  }
  if (error.code === "quota_exceeded") {
    return t("quotas.errors.exceeded");
  }
  if (typeof error.message === "string" && error.message.trim()) {
    return mapQuotaErrorMessage(error.message, t) || error.message;
  }
  return defaultFallback;
}

function mapQuotaErrorMessage(text: string, t: Translate): string | null {
  const lower = text.toLowerCase();
  if (lower.includes("quota exceeded")) {
    return t("quotas.errors.exceeded");
  }
  if (lower.includes("indexed size unavailable")) {
    return t("quotas.usageSyncPending");
  }
  return null;
}

/** Shows a move/copy failure in the popup and as a browser notification */
export function notifyMoveCopyFailure(error: MoveCopyError | string | null | undefined, fallback?: string): void {
  const message = extractMoveCopyErrorMessage(error, fallback);
  notify.showError(message);
  notifyOperationError(message);
}
