/** from backend web.wopiSessionResponse */
export interface WopiSession {
  actionUrl: string;
  accessToken: string;
  accessTokenTtl: number;
  mode: "edit" | "view";
  product: "collabora" | "onlyoffice" | "generic";
}

export interface OnlyOfficeRequest {
  path: string;
  source?: string;
  hash?: string;
}

/** from backend web.onlyofficeClientConfigGetHandler */
export interface OnlyOfficeConfig {
  document: {
    fileType: string;
    key: string;
    title: string;
    url: string;
    permissions: {
      edit: "edit" | "view";
      download: boolean;
      print: boolean;
    };
  };
  editorConfig: {
    callbackUrl: string;
    user: { id: string; name: string };
    customization: { autosave: boolean; forcesave: boolean; uiTheme: string };
    lang: string;
    mode: "edit" | "view";
  };
  /** Only when a JWT secret is configured */
  token?: string;
  /** Set by the client before mounting the editor */
  type?: "mobile" | "desktop";
}
