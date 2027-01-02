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

/** from backend share.FrontendShareInfo and share.ShareLimits */
export interface ShareSettings extends ShareDefaults {
  downloadURL?: string;
  shareURL?: string;
  faviconUrl?: string;
  bannerUrl?: string;
  sourceURL?: string;
  hasPassword?: boolean;
  canEditShare?: boolean;
  singleFileShare?: boolean;
  quotaUsedBytes?: number;
  quotaAvailableBytes?: number;
}

/** from backend share.ShareFrontend */
export interface Share extends ShareSettings {
  hash: string;
  path: string;
  expire: number;
  downloads?: number;
  source?: string;
  customHash?: string;
  username?: string;
  pathExists?: boolean;
  quotaReservedBytes?: number;
  disabled?: boolean;
}

/** from backend share.SharePostBody */
export interface SharePayload extends ShareDefaults {
  hash?: string;
  path?: string;
  source?: string;
  password?: string;
  customHash?: string;
  expires?: string;
  unit?: string;
}

/** GET /public/api/share/info */
export interface PublicShareInfo extends ShareSettings {
  folderQuotas?: ShareInfoObject["folderQuotas"];
  status?: number;
  message?: string;
}

export interface PinnedItemPatch {
  hash: string;
  path: string;
  name: string;
  action?: "add" | "remove";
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

export type ShareFormTarget = Partial<
  Omit<ShareDefaultsForm, "downloadsLimit" | "maxBandwidth"> & { downloadsLimit: string; maxBandwidth: string }
>;
