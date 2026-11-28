import type { CustomTheme, DarkMode, ExternalLink } from "./settings.ts";

/** Config the server embeds in the page (backend/internal/web/static.go, `#app-config`) */
export interface GlobalVars {
  name: string;
  baseURL: string;
  version: string;
  commitSHA: string;
  devMode: boolean;
  playwrightTest: boolean;
  /** Set by the server on pages that carry a CSP nonce */
  cspNonce?: string;

  // appearance
  darkMode: DarkMode;
  lightBackground: string;
  darkBackground: string;
  eventBasedThemes: boolean;
  userSelectableThemes: Record<string, CustomTheme> | null;
  loginIcon: string;
  loginButtonText: string;
  oidcLoginButtonText: string;
  passkeyLoginButtonText: string;
  disableSidebar: boolean;
  disableNavButtons: boolean;
  disablePWAInstall: boolean;
  disableExternal: boolean;
  externalLinks: ExternalLink[] | null;
  externalUrl: string;
  singleClick: boolean;
  shareHash: string;

  // auth
  signup: boolean;
  noAuth: boolean;
  passwordAvailable: boolean;
  passwordMinLength: number;
  oidcAvailable: boolean;
  jwtAvailable: boolean;
  proxyAvailable: boolean;
  ldapAvailable: boolean;
  passkeyAvailable: boolean;
  recaptcha: boolean;
  recaptchaHost: string;
  recaptchaKey: string;

  // search and previews
  minSearchLength: number;
  searchResultsLimit: number;
  enableThumbs: boolean;
  /** Read by the slideshow, but the backend does not send it yet, so HEIC slides are never converted */
  enableHeicConversion?: boolean;
  ffmpegAvailable: boolean;
  docPreviewExtensions: string[];
  textPreviewMimeTypes: string[];

  // office integration
  onlyOfficeUrl: string;
  officeProduct: string;
  /** extension -> WOPI editor action url */
  officeExtensions: Record<string, string>;

  /** URL of the available update, empty when up to date */
  updateAvailable: string;
  webdavDisabled: boolean;
}
