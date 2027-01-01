export type QuotaMeter = "index_size" | "index_scope" | "accounted";

export type QuotaUnit = "mb" | "gb";

/** from backend web.folderQuotaResponse */
export interface QuotaSnapshot {
  limitBytes?: number;
  usedBytes?: number;
  reservedBytes?: number;
  meter?: QuotaMeter;
  configuredMeter?: QuotaMeter;
  effectiveMeter?: QuotaMeter;
  measurementStatus?: "ready" | "accounted_fallback";
}

export interface FolderQuota extends QuotaSnapshot {
  source: string;
  path: string;
  limitBytes: number;
}

export interface QuotaCreateBody {
  source: string;
  path: string;
  username?: string;
  limitBytes: number;
  meter?: QuotaMeter;
}

export interface QuotaUpdateBody {
  limitBytes?: number;
  meter?: QuotaMeter;
}
