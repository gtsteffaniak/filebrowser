import { fetchJSON } from "@/api/utils.ts";
import { getters, mutations, state } from "@/store/index.ts";
import { notify } from "@/notify/index.ts";
import i18n from "@/i18n/index.ts";
import { getApiPath, getPublicApiPath } from "@/utils/files/url.ts";
import { notifyOperationError } from "@/notify/appNotifications.js";

import type { ShareInfoObject } from "@/types/shares.ts";
import type { QuotaSnapshot } from "@/types/quota.ts";

/** What can be read from a failed upload request */
export interface UploadFailure {
  message?: string;
  status?: number;
  response?: {
    status?: number;
    responseText?: string;
  };
}

/** JSON body of an upload error response */
interface UploadErrorPayload {
  code?: string;
  message?: string;
}

interface UploadSizeEntry {
  file?: File;
}

export function sumUploadItemBytes(items: UploadSizeEntry[]): number {
  return items.reduce((sum, item) => sum + (item.file?.size ?? 0), 0);
}

function normalizeQuotaPath(path: string): string {
  if (!path || path === "/") {
    return "/";
  }
  const trimmed = path.replace(/\/+$/, "");
  return trimmed || "/";
}

function wouldExceedQuota(snapshot: QuotaSnapshot, uploadBytes: number): boolean {
  const limit = snapshot.limitBytes ?? 0;
  if (limit <= 0) {
    return false;
  }
  const used = snapshot.usedBytes ?? 0;
  const reserved = snapshot.reservedBytes ?? 0;
  return used + reserved + uploadBytes > limit;
}

async function fetchFolderQuotaSnapshot(source: string, destinationPath: string): Promise<QuotaSnapshot | null> {
  const path = normalizeQuotaPath(destinationPath);
  try {
    const params: { source: string; path?: string } = { source };
    if (path !== "/") {
      params.path = path;
    }
    const raw = await fetchJSON<QuotaSnapshot | QuotaSnapshot[]>(getApiPath("quotas", params));
    const data = Array.isArray(raw) ? raw[0] : raw;
    if (!data?.limitBytes || data.limitBytes <= 0) {
      return null;
    }
    return {
      usedBytes: data.usedBytes,
      reservedBytes: data.reservedBytes,
      limitBytes: data.limitBytes,
    };
  } catch {
    return null;
  }
}

/** Folder quotas applicable to this share root (from share/info). */
function getShareFolderQuotaSnapshots(): QuotaSnapshot[] {
  if (!getters.isShare()) {
    return [];
  }
  const quotas = state.shareInfo?.folderQuotas;
  if (!Array.isArray(quotas)) {
    return [];
  }
  return quotas.filter((q) => (q.limitBytes ?? 0) > 0);
}

function getShareLinkQuotaSnapshot(): QuotaSnapshot | null {
  if (!getters.isShare()) {
    return null;
  }
  const limit = state.shareInfo?.quotaLimitBytes ?? 0;
  if (limit <= 0) {
    return null;
  }
  const used = state.shareInfo.quotaUsedBytes ?? 0;
  const available = state.shareInfo.quotaAvailableBytes;
  const reserved = typeof available === "number" ? Math.max(0, limit - used - available) : 0;
  return { limitBytes: limit, usedBytes: used, reservedBytes: reserved };
}

/**
 * Refresh share quota fields when the page was loaded before folderQuotas existed.
 */
async function refreshShareQuotaSnapshotsIfNeeded(): Promise<void> {
  if (!getters.isShare()) {
    return;
  }
  const share = state.shareInfo;
  if (share?.folderQuotas?.length) {
    return;
  }
  const hash = share?.hash;
  if (!hash) {
    return;
  }
  try {
    const response = await fetch(getPublicApiPath("share/info", { hash }));
    if (!response.ok) {
      return;
    }
    const info = (await response.json()) as Partial<ShareInfoObject> | null;
    if (!info) {
      return;
    }
    mutations.setShareInfo({
      folderQuotas: info.folderQuotas,
      quotaLimitBytes: info.quotaLimitBytes,
      quotaUsedBytes: info.quotaUsedBytes,
      quotaAvailableBytes: info.quotaAvailableBytes,
    });
  } catch {
    // Best-effort; uploads proceed when quota data is unavailable.
  }
}

async function resolveFolderQuotaSnapshots(destinationPath: string): Promise<QuotaSnapshot[]> {
  if (getters.isShare()) {
    await refreshShareQuotaSnapshotsIfNeeded();
  }

  const shareFolderQuotas = getShareFolderQuotaSnapshots();
  if (shareFolderQuotas.length > 0) {
    return shareFolderQuotas;
  }

  if (getters.isShare()) {
    return [];
  }

  const source = state.req?.source;
  if (!source) {
    return [];
  }

  const snap = await fetchFolderQuotaSnapshot(source, destinationPath);
  return snap ? [snap] : [];
}

export function parseUploadErrorPayload(err: UploadFailure): UploadErrorPayload | null {
  const text = err?.response?.responseText || "";
  const start = text.indexOf("{");
  if (start < 0) {
    return null;
  }
  try {
    return JSON.parse(text.slice(start)) as UploadErrorPayload | null;
  } catch {
    return null;
  }
}

export function isQuotaExceededError(err: UploadFailure): boolean {
  const status = err?.status ?? err?.response?.status;
  if (status === 507) {
    return true;
  }
  const payload = parseUploadErrorPayload(err);
  if (payload?.code === "quota_exceeded") {
    return true;
  }
  const message = String(err?.message || payload?.message || "").toLowerCase();
  return message.includes("quota exceeded");
}

/** The server's own message when it says something else than "quota exceeded" */
export function extractQuotaErrorMessage(err: UploadFailure): string {
  const payload = parseUploadErrorPayload(err);
  const message = payload?.message;
  if (
    payload?.code !== "quota_exceeded" &&
    typeof message === "string" &&
    message.trim() &&
    !message.toLowerCase().includes("quota exceeded")
  ) {
    return message;
  }
  return i18n.global.t("quotas.errors.exceeded");
}

/** Notifies and returns true when adding `growthBytes` would exceed a folder or share quota */
async function rejectIfQuotaExceeded(destinationPath: string, growthBytes: number): Promise<boolean> {
  if (growthBytes <= 0) {
    return false;
  }

  const snapshots = await resolveFolderQuotaSnapshots(destinationPath);
  const shareSnapshot = getShareLinkQuotaSnapshot();
  if (shareSnapshot) {
    snapshots.push(shareSnapshot);
  }

  if (!snapshots.some((snapshot) => wouldExceedQuota(snapshot, growthBytes))) {
    return false;
  }
  const message = i18n.global.t("quotas.errors.exceeded");
  notify.showError(message);
  notifyOperationError(message);
  return true;
}

/** Block save when growth would exceed folder or share quota. */
export function rejectPutIfQuotaExceeded(
  destinationPath: string,
  newByteLength: number,
  oldByteLength = 0,
): Promise<boolean> {
  return rejectIfQuotaExceeded(destinationPath, newByteLength - oldByteLength);
}

/** Block upload when known batch size exceeds folder or share quota. */
export function rejectUploadIfQuotaExceeded(destinationPath: string, items: UploadSizeEntry[]): Promise<boolean> {
  return rejectIfQuotaExceeded(destinationPath, sumUploadItemBytes(items));
}
