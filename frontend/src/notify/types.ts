// For now as separate file, we can inline when notify itself is typescript too.

/** Button as stored in the notification history; functions do not survive serialization */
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
