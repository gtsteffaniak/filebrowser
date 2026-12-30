import i18n from "@/i18n/index.ts"
import { mutations, state } from "@/store/index.ts"
import { getObjectProperty } from "@/utils/browser/object.ts"
import { resolveHistoryNotificationButtons } from "@/notify/notificationActions.ts"

export interface NotificationHistoryButton {
  label: string;
  className?: string;
  keepOpen?: boolean;
  primary?: boolean;
  actionType?: string | null;
  actionData?: { source: string | null; path: string; isShare: boolean } | null;
  /** In memory only, lost when the history is restored from sessionStorage */
  _action?: (() => void) | null;
}

export interface NotificationHistoryEntry {
  id: string;
  type: "success" | "error" | "action";
  message: string;
  icon?: string;
  buttons: NotificationHistoryButton[] | null;
  timestamp: number;
  persistent?: boolean;
}

export type NotificationType = NotificationHistoryEntry["type"];
export type ToastType = "success" | "error" | "info" | "warning";

/** Anything callers report: text, a thrown error or an API error body */
export type NotificationMessage = Error | string | number | boolean | object | null | undefined;

export interface NotificationButton extends Omit<NotificationHistoryButton, "_action"> {
  action?: () => void;
}

export interface NotificationOptions {
  /** If true, the notification won't auto-close */
  persistent?: boolean;
  /** @deprecated use persistent */
  autoclose?: boolean;
  icon?: string;
  buttons?: NotificationButton[];
}

export interface ActiveNotification {
  id: string;
  type: NotificationType;
  message: string;
  icon?: string;
  buttons?: NotificationButton[];
  autoclose: boolean;
  isMultipleSelection: boolean;
  timeoutId: ReturnType<typeof setTimeout> | null;
  timeoutStartTime: number | null;
  timeoutRemaining: number | null;
  /** 0-100 */
  progress: number;
  progressInterval: ReturnType<typeof setInterval> | null;
}

export interface ToastOptions {
  /** Material symbol name */
  icon?: string;
  /** Milliseconds before auto-close, 0 keeps it open */
  duration?: number;
}

export interface Toast {
  id: string;
  type: ToastType;
  message: string;
  icon: string;
  timeoutId: ReturnType<typeof setTimeout> | null;
}

const AUTO_CLOSE_MS = 5000;
const PROGRESS_STEP_MS = 25;
const TOAST_MS = 2000;
const ERROR_TOAST_MS = 3000;
const WARNING_TOAST_MS = 2500;
const HISTORY_KEY = "notificationHistory";
const PENDING_TOAST_KEY = "pendingToast";

const TOAST_ICONS: Record<ToastType, string> = {
  success: "check_circle",
  error: "error",
  info: "info",
  warning: "warning",
};

let notifications: ActiveNotification[] = []
const toasts: Toast[] = []

let updateCallback: ((notifications: ActiveNotification[]) => void) | null = null
let toastUpdateCallback: ((toasts: Toast[]) => void) | null = null

export function setUpdateCallback(callback: (notifications: ActiveNotification[]) => void): void {
  updateCallback = callback
}

export function setToastUpdateCallback(callback: (toasts: Toast[]) => void): void {
  toastUpdateCallback = callback
}

function generateId(): string {
  return `notification-${Date.now()}-${Math.random().toString(36).slice(2, 11)}`
}

function notifyUpdate(): void {
  updateCallback?.([...notifications])
}

function notifyToastUpdate(): void {
  toastUpdateCallback?.([...toasts])
}

/** Turns any reported value into display text, formatting API errors as "status: message" */
function parseMessage(message: NotificationMessage): string {
  const text =
    message instanceof Error || typeof message === "string"
      ? String(message)
      : (JSON.stringify(message) ?? String(message))

  try {
    const body: { status?: number | string; message?: string } | null = JSON.parse(text.replace(/^Error:\s*/, ""))
    if (body && typeof body === "object" && Object.hasOwn(body, "status") && Object.hasOwn(body, "message")) {
      return `${body.status}: ${body.message}`
    }
    return text
  } catch {
    return message instanceof Error ? message.message || text : text
  }
}

function clearTimers(notification: ActiveNotification): void {
  if (notification.timeoutId) {
    clearTimeout(notification.timeoutId)
    notification.timeoutId = null
  }
  if (notification.progressInterval) {
    clearInterval(notification.progressInterval)
    notification.progressInterval = null
  }
}

/** Auto-closes the notification after `remaining` ms, updating its progress until then */
function startCountdown(notification: ActiveNotification, remaining: number): void {
  const startTime = Date.now() - (AUTO_CLOSE_MS - remaining)
  notification.timeoutStartTime = startTime
  notification.timeoutRemaining = null
  notification.timeoutId = setTimeout(() => closeNotification(notification.id), remaining)
  notification.progressInterval = setInterval(() => {
    notification.progress = Math.max(0, 100 - ((Date.now() - startTime) / AUTO_CLOSE_MS) * 100)
    notifyUpdate()
  }, PROGRESS_STEP_MS)
}

/** The history without button functions, which can't be serialized */
function saveHistory(): void {
  try {
    const history = state.notificationHistory.map((entry) => ({
      ...entry,
      buttons: entry.buttons?.map(({ _action, ...button }) => button) ?? null,
    }))
    sessionStorage.setItem(HISTORY_KEY, JSON.stringify(history))
  } catch (error) {
    console.error("Failed to save notification history:", error)
  }
}

export function showPopup(type: NotificationType, message: NotificationMessage, options: NotificationOptions = {}): void {
  const { persistent = false, autoclose, icon, buttons } = options
  // Action notifications stay open unless told otherwise.
  const shouldAutoClose = !persistent && (autoclose ?? type !== "action")
  const parsedMessage = parseMessage(message)

  const notification: ActiveNotification = {
    id: generateId(),
    type,
    message: parsedMessage,
    icon,
    buttons,
    autoclose: !persistent,
    isMultipleSelection: true,
    timeoutId: null,
    timeoutStartTime: null,
    timeoutRemaining: null,
    progress: 100,
    progressInterval: null,
  }

  notifications.push(notification)
  notifyUpdate()

  state.notificationHistory.push({
    id: notification.id,
    type,
    message: parsedMessage,
    icon,
    buttons:
      buttons?.map(({ action, ...button }) => ({
        ...button,
        actionType: button.actionType || (action ? "function" : null),
        actionData: button.actionData || null,
        _action: action ?? null,
      })) ?? null,
    timestamp: Date.now(),
    persistent,
  })
  saveHistory()

  if (shouldAutoClose) {
    startCountdown(notification, AUTO_CLOSE_MS)
  }
}

export function closeNotification(notificationId: string): void {
  const index = notifications.findIndex((n) => n.id === notificationId)
  const notification = notifications.at(index)
  if (index === -1 || !notification) {
    return
  }

  clearTimers(notification)
  if (notification.isMultipleSelection && state.multiple) {
    mutations.setMultiple(false)
  }
  notifications.splice(index, 1)
  notifyUpdate()
}

export function closePopUp(): void {
  for (const notification of notifications) {
    clearTimers(notification)
  }
  if (state.multiple && notifications.some((n) => n.isMultipleSelection)) {
    mutations.setMultiple(false)
  }
  notifications = []
  notifyUpdate()
}

export function getNotifications(): ActiveNotification[] {
  return [...notifications]
}

export function showSuccess(message: NotificationMessage, options: NotificationOptions = {}): void {
  showPopup("success", message, options)
}

export function showError(message: NotificationMessage, options: NotificationOptions = {}): void {
  showPopup("error", message, options)
  console.error(message)
}

export function showMultipleSelection(): void {
  showPopup("success", i18n.global.t("files.multipleSelectionEnabled"), { persistent: true })
}

export function hideMultipleSelection(): void {
  const multipleNotification = notifications.find((n) => n.isMultipleSelection)
  if (multipleNotification) {
    closeNotification(multipleNotification.id)
  }
}

/** Pauses the countdown of the hovered notification. */
export function pauseAutoClose(notificationId: string): void {
  const notification = notifications.find((n) => n.id === notificationId)
  if (!notification?.timeoutId || notification.timeoutStartTime === null) {
    return
  }
  const elapsed = Date.now() - notification.timeoutStartTime
  notification.timeoutRemaining = Math.max(0, AUTO_CLOSE_MS - elapsed)
  notification.progress = Math.max(0, 100 - (elapsed / AUTO_CLOSE_MS) * 100)
  clearTimers(notification)
  notifyUpdate()
}

export function resumeAutoClose(notificationId: string): void {
  const notification = notifications.find((n) => n.id === notificationId)
  if (notification?.autoclose && !notification.timeoutId && notification.timeoutRemaining) {
    startCountdown(notification, notification.timeoutRemaining)
    notifyUpdate()
  }
}

export function getNotificationProgress(notificationId: string): number {
  return notifications.find((n) => n.id === notificationId)?.progress || 100
}

// ============================================================================
// Toast Notifications
// ============================================================================
// Usage examples:
//   import { notify } from "@/notify";
//
//   notify.showSuccessToast("File saved!");
//   notify.showErrorToast("Failed to save file");
//   notify.showInfoToast("Processing...");
//   notify.showWarningToast("Disk space is low");
//
//   // With custom icon and duration:
//   notify.showSuccessToast("Done!", { icon: "check", duration: 3000 });
//   notify.showToast("info", "Custom message", { icon: "star", duration: 5000 });
// ============================================================================

export function getToasts(): Toast[] {
  return [...toasts]
}

export function closeToast(toastId: string): void {
  const index = toasts.findIndex((t) => t.id === toastId)
  if (index === -1) {
    return
  }
  const timeoutId = toasts.at(index)?.timeoutId
  if (timeoutId) {
    clearTimeout(timeoutId)
  }
  toasts.splice(index, 1)
  notifyToastUpdate()
}

export function showToast(type: ToastType, message: string, options: ToastOptions = {}): void {
  const { icon = getObjectProperty(TOAST_ICONS, type) ?? TOAST_ICONS.info, duration = TOAST_MS } = options
  const toast: Toast = { id: generateId(), type, message, icon, timeoutId: null }

  toasts.push(toast)
  notifyToastUpdate()

  if (duration > 0) {
    toast.timeoutId = setTimeout(() => closeToast(toast.id), duration)
  }
}

/**
 * Store a toast to show once after the next full page load.
 * Use before window.location navigation, which drops the in-memory toast queue.
 */
export function queueToastForNextPage(type: ToastType, message: string): void {
  try {
    sessionStorage.setItem(PENDING_TOAST_KEY, JSON.stringify({ type, message }))
  } catch {
    // sessionStorage unavailable
  }
}

/** Show and clear a toast queued by queueToastForNextPage */
export function showPendingToast(): void {
  try {
    const raw = sessionStorage.getItem(PENDING_TOAST_KEY)
    sessionStorage.removeItem(PENDING_TOAST_KEY)
    if (!raw) {
      return
    }
    const { type, message }: { type?: ToastType; message?: string } = JSON.parse(raw)
    if (type && Object.hasOwn(TOAST_ICONS, type) && typeof message === "string" && message !== "") {
      showToast(type, message)
    }
  } catch {
    // sessionStorage unavailable
  }
}

export function showSuccessToast(message: string, options: ToastOptions = {}): void {
  showToast("success", message, options)
}

export function showErrorToast(message: string, options: ToastOptions = {}): void {
  showToast("error", message, { duration: ERROR_TOAST_MS, ...options })
}

export function showInfoToast(message: string, options: ToastOptions = {}): void {
  showToast("info", message, options)
}

export function showWarningToast(message: string, options: ToastOptions = {}): void {
  showToast("warning", message, { duration: WARNING_TOAST_MS, ...options })
}

export { resolveHistoryNotificationButtons }
