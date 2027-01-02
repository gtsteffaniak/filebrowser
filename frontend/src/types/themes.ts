export interface ThemeListItem {
  id: string;
  name: string;
  scope: "system" | "private";
  bundled: boolean;
  ownerId?: string;
  revision: number;
  rawBytes: number;
  updatedAt: number;
}

export interface ThemeQuotaInfo {
  limit: number;
  used: number;
  disabled: boolean;
  canCreate: boolean;
}

export interface SelectableThemes {
  system: ThemeListItem[];
  mine: ThemeListItem[];
  quota: ThemeQuotaInfo;
}

export interface ThemeDetail extends ThemeListItem {
  source: string;
  policyVersion: number;
  readOnly: boolean;
}

export interface CurrentThemePayload {
  id: string;
  css: string;
}
