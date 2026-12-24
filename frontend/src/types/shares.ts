import type { QuotaUnit } from "./quota.ts";
import type { ShareDefaults } from "./settings.ts";

export interface ShareInfoObject {
  isShare: boolean;
  disableThumbnails: boolean;
  hash: string;
  token: string;
  subPath: string;
  passwordValid: boolean;
  enforceDarkLightMode: string;
  disableSidebar: boolean;
  isValid: boolean;
  shareType: string;
  hasPassword?: boolean;
  title: string;
  description: string;
  viewMode?: string;
  singleFileShare?: boolean;
  disableFileViewer?: boolean;
  allowModify?: boolean;
  allowCreate?: boolean;
  allowReplacements?: boolean;
  allowDelete?: boolean;
  canEditShare?: boolean;
  disableDownload?: boolean;
  /** Each download request counts toward a limit set by the share owner. */
  downloadsLimited?: boolean;
  showHidden?: boolean;
  quotaLimitBytes?: number;
  quotaUsedBytes?: number;
  quotaAvailableBytes?: number;
  /** Applicable folder storage quotas for this share root (from share/info). */
  folderQuotas?: Array<{
    limitBytes: number;
    usedBytes?: number;
    reservedBytes?: number;
  }>;
}

/** Form-only fields that {@link ShareDefaults} stores as `allowedUsernames` and `quotaLimitBytes` */
export interface ShareDefaultsFormExtras {
  allowedUsernames: string;
  enableAllowedUsernames: boolean;
  quotaEnabled: boolean;
  quotaCustomAmount: number;
  quotaCustomUnit: QuotaUnit;
}

export type ShareDefaultsForm = Omit<ShareDefaults, "allowedUsernames"> & ShareDefaultsFormExtras;

/** Share prompt form the admin defaults are applied onto */
export type ShareFormTarget = Partial<
  Omit<ShareDefaultsForm, "downloadsLimit" | "maxBandwidth"> & { downloadsLimit: string; maxBandwidth: string }
>;
