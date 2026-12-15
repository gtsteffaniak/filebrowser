// Store type definitions

import type { Component } from "vue";

export interface FileListItem {
  name: string;
  path: string;
  size?: number;
  type?: string;
  source?: string;
  modified?: string;
  created?: string;
  hasPreview?: boolean;
  viewToken?: string;
  isShared?: boolean;
  pinned?: boolean;
  hidden?: boolean;
  metadata?: MediaMetadata;
}

export interface InfoItem extends FileListItem {
  subtitles?: SubtitleTrack[];
  token?: string;
  hash?: string;
  onlyOfficeId?: string;
}

/** from backend utils.SubtitleTrack. */
export interface SubtitleTrack {
  name: string;
  language?: string;
  srclang?: string;
  title?: string;
  index?: number;
  codec?: string;
  embedded: boolean;
}

/** from backend iteminfo.MediaMetadata. */
export interface MediaMetadata {
  title?: string;
  artist?: string;
  album?: string;
  year?: number;
  genre?: string;
  track?: number;
  duration?: number;
  videoCodec?: string;
  audioCodec?: string;
  container?: string;
  albumArt?: string;
  hasLyrics?: boolean;
}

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

export type AccessRuleCategory = "user" | "group" | "all";

/** from backend access.FrontendRuleSet */
export interface AccessRuleSet {
  users: string[];
  groups: string[];
}

/** from backend access.FrontendAccessRule */
export interface AccessRule {
  denyAll?: boolean;
  deny: AccessRuleSet;
  allow: AccessRuleSet;
  sourceDenyDefault: boolean;
  pathExists: boolean;
}

/** List items have their position in `req.items` (by mutations.replaceRequest) */
export interface fileListItemIndex extends FileListItem {
  index: number;
}

export interface ReqObject {
  // Base properties always present
  sorting: {
    by: string;
    asc: boolean;
  };
  items: FileListItem[];
  numDirs: number;
  numFiles: number;

  // File-specific properties (added dynamically)
  name?: string;
  path?: string;
  size?: number;
  type?: string;
  source?: string;
  content?: string;
  modified?: string;
  created?: string;
  hasPreview?: boolean;
  subtitles?: SubtitleTrack[];
  viewToken?: string;
  parentDirItems?: FileListItem[];
  onlyOfficeId?: string;
  hasUpdate?: boolean;
  isDir?: boolean;
  metadata?: MediaMetadata;

  // Directory listing properties
  listing?: FileListItem[];
}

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

export interface Permissions {
  share?: boolean;
  modify?: boolean;
  create?: boolean;
  delete?: boolean;
  download?: boolean;
  admin?: boolean;
  api?: boolean;
  archive?: boolean;
  realtime?: boolean;
}

export interface DisplayPreference {
  viewMode?: string;
  sorting?: {
    by: string;
    asc: boolean;
  };
}

export interface SidebarLink {
  category?: string;
  sourceName?: string;
  [key: string]: unknown;
}

export interface Prompt {
  id?: number | undefined;
  name?: string | undefined;
  parentId?: number | undefined;
  pinned?: boolean | undefined;
  confirm?: unknown;
  action?: unknown;
  props?: Record<string, unknown> | undefined;
  discard?: unknown;
  cancel?: unknown;
}

/** Scope quota snapshot from GET /api/settings/sources (sidebar usage bar). */
export interface ScopeQuotaInfo {
  quotaKind?: string;
  limitBytes: number;
  usedBytes?: number;
  reservedBytes?: number;
  meter?: string;
  configuredMeter?: string;
  effectiveMeter?: string;
  measurementStatus?: string;
}

export interface SourceInfo {
  pathPrefix?: string | undefined;
  used: number;
  total: number;
  usedAlt: number;
  totalRoot: number;
  usedAltRoot: number;
  usedPercentage: number;
  usageScopeMismatch?: boolean | undefined;
  status: string;
  name: string;
  files: number;
  folders: number;
  lastIndex: number;
  quickScanDurationSeconds: number;
  fullScanDurationSeconds: number;
  complexity: number;
  scanners: unknown[];
  readOnly: boolean;
  private: boolean;
  indexingDisabled?: boolean | undefined;
  scopeQuota?: ScopeQuotaInfo | undefined;
}

/** Raw shape of a single source entry as sent by /api/settings/sources or SSE updates. */
export interface SourceInfoUpdate {
  used?: number;
  total?: number;
  usedAlt?: number;
  totalRoot?: number;
  usedAltRoot?: number;
  usageScopeMismatch?: boolean;
  status?: string;
  name?: string;
  numFiles?: number;
  numDirs?: number;
  lastIndexedUnixTime?: number;
  quickScanDurationSeconds?: number;
  fullScanDurationSeconds?: number;
  complexity?: number;
  scanners?: unknown[];
  readOnly?: boolean;
  private?: boolean;
  indexingDisabled?: boolean;
  scopeQuota?: ScopeQuotaInfo;
}

export interface SourceFilePermissions {
  view: boolean;
  download: boolean;
  modify: boolean;
  create: boolean;
  delete: boolean;
}

export interface UserScope {
  name: string;
  scope: string;
  permissions?: SourceFilePermissions;
}

export interface UserObject {
  preview: {
    video: boolean;
    audio: boolean;
    image: boolean;
    models: boolean;
    popup: boolean;
    autoplayMedia?: boolean;
    office?: boolean;
    folder?: boolean;
    motionVideoPreview?: boolean;
    disableHideSidebar?: boolean;
  };
  loginType: string;
  username: string;
  quickDownloadEnabled: boolean;
  gallerySize: number;
  singleClick: boolean;
  stickySidebar: boolean;
  hideFilesInTree: boolean,
  deleteAfterArchive: boolean,
  deleteWithoutConfirming?: boolean;
  locale: string;
  viewMode: string;
  showHidden: boolean;
  disableSearchOptions?: boolean;
  scopes: UserScope[];
  permissions: Permissions;
  /** Theme preference: "auto" (follow system), "dark", "light". Legacy booleans are tolerated. */
  darkMode: boolean | "auto" | "dark" | "light";
  disableSettings: boolean;
  showAdvancedProfile?: boolean;
  allowCustomShareURL?: boolean;
  debugOffice: boolean;
  preferEditorForMarkdown: boolean;
  preferEditorForHtml: boolean;
  showCopyPath?: boolean;
  showSelectMultiple?: boolean;
  showTypeColumn?: boolean;
  showCreationDateColumn?: boolean;
  hideFileExt?: string;
  newFileTemplate?: string[];
  themeColor?: string;
  sidebarLinks?: SidebarLink[];
  toolAccess?: Record<string, boolean>;
  effectiveToolAccess?: Record<string, boolean>;
  profile: {
    username: string;
    email: string;
    avatarUrl: string;
  };
  // Optional properties that may be added dynamically
  disableViewingExt?: string;
  disablePreviewExt?: string;
  disableOnlyOfficeExt?: string;
  displayNames?: string[];
  id?: number;
  password?: string;
  scope?: string;
  rules?: unknown[];
  lockPassword?: boolean;
  requirePasswordChange?: boolean;
  hideDotfiles?: boolean;
  sorting?: {
    by: string;
    asc: boolean;
  };
  dateFormat?: boolean;
  perm?: unknown;
  email?: string;
  avatarUrl?: string;
  fileLoading?: {
    maxConcurrentUpload?: number;
    uploadChunkSizeMb?: number;
    uploadStallTimeoutSeconds?: number;
    clearAll?: boolean;
    preserveModTime?: boolean;
    downloadChunkSizeMb?: number;
    maxConcurrent?: number;
    chunkSizeMb?: number;
  };
}

export interface RouteObject {
  name?: string | symbol | null | undefined;
  path?: string;
  fullPath?: string;
  params?: unknown;
  query?: unknown;
}

export interface StoreState {
  disableEventThemes: boolean;
  // Reactive snapshot of the OS color-scheme, so "auto" re-resolves when the
  // system switches appearance. Kept in the reactive store on purpose.
  systemDark: boolean;
  tooltip: {
    show: boolean;
    content: string;
    component: Component | null;
    componentProps: Record<string, unknown> | null;
    x: number;
    y: number;
    pointerEvents: boolean;
    width: number | null;
  };
  previousHistoryItem: {
    name: string;
    source: string;
    path: string;
    isShare?: boolean;
    returnTo?: string;
  } | null;
  contextMenuHasItems: boolean;
  deletedItem: boolean;
  pendingHighlight: { path: string; source?: string } | null;
  searchResults: {
    kind: "quick" | "advanced";
    key?: string;
    items: FileListItem[];
    form?: Record<string, unknown>;
    sorting?: { by: string; asc: boolean };
    focus?: { source?: string; path: string };
  } | null;
  showOverflowMenu: boolean;
  sessionId: string;
  isSafari: boolean;
  activeSettingsView: string;
  isSearchActive: boolean;
  showSidebar: boolean;
  displayPreferences: unknown;
  enforcedUserDefaults: {
    listing?: {
      viewMode?: string;
      newFileTemplate?: boolean;
    };
  };
  /** Runtime media state for all UI (player, listings, previews); null until loaded. */
  mediaSettings: {
    enabled: boolean;
    profiles: string[];
    maxConcurrentPerUser: number;
    /** Per image preview type (e.g. heic, jxl): conversion active on this server. */
    imagePreview: Partial<Record<'heic' | 'jxl' | 'jpeg', boolean>>;
  } | null;
  sidebarLinkDefaultsPolicy: {
    items?: Array<{
      enabled?: boolean;
      enforced?: boolean;
      link?: SidebarLink;
    }>;
    sources?: string[];
  };
  toolAccessDefaultsPolicy: {
    items?: Array<{
      toolId?: string;
      enabled?: boolean;
      enforced?: boolean;
    }>;
  };
  shareDefaultsPolicy: {
    values?: Record<string, unknown>;
    enforced?: Record<string, boolean>;
  };
  usages: unknown;
  editor: {
    instance: unknown;
    dirty: boolean;
    saveHandler: (() => Promise<void>) | null;
    jsonFormatted: boolean;
    /** Vim mode shown in the status bar (e.g. "NORMAL"); null unless the editor uses vim keys */
    vimMode: string | null;
    stats: {
      lines: number | null;
      words: number | null;
      chars: number | null;
    };
    fontSize: number;
    markdownSplitView: boolean;
    scrollRatio: number;
    scrollSource: 'editor' | 'viewer' | null;
    scrollPath: string;
  };
  realtimeActive: boolean | undefined;
  realtimeDownCount: number;
  popupPreviewSourceInfo: {
    source: string;
    path: string;
    size?: string;
    url?: string;
    modified?: string;
    type?: "3d" | "text";
    /** Text preview API URL, set when type is "text". */
    textUrl?: string;
    fbdata?: {
      name: string;
      path: string;
      source: string;
      size?: number;
      type: string;
      viewToken?: string;
      parentDirItems?: FileListItem[];
    };
  } | null;
  shareInfo: ShareInfoObject;
  seenUpdate?: string | null;
  sources: {
    current: string;
    count: number;
    hasSourceInfo: boolean;
    info: Record<string, SourceInfo>;
    defaultSource?: string;
  };
  user: UserObject;
  req: ReqObject;
  listing: {
    category: string;
    letter: string;
    scrolling: boolean;
    scrollRatio: number;
    listingScrollTop: number;
  };
  previewRaw: string;
  oldReq: unknown;
  /** Sort config for destination picker dialogs (copy/move/archive). Independent of the main listing sort. */
  pickerSorting: {
    by: string;
    asc: boolean;
  } | null;
  clipboard: {
    key: string;
    items: unknown[];
    path?: string | undefined;
  };
  sharePassword: string;
  loading: Record<string, unknown>;
  reload: boolean;
  selected: (number | FileListItem)[];
  lastSelectedIndex: number | null;
  multiple: boolean;
  upload: {
    uploads: Record<string, { id: string | number; type: string; file: { name: string; type: string; size?: number } }>;
    queue: unknown[];
    progress: number[];
    sizes: number[];
    isUploading: boolean;
  };
  prompts: Prompt[];
  promptIdCounter: number;
  show: unknown;
  showConfirm: unknown;
  route: RouteObject;
  settings: {
    signup: boolean;
    createUserDir: boolean;
    userHomeBasePath: string;
    rules: unknown[];
    frontend: {
      disableExternal: boolean;
      name: string;
      files: string;
    };
  };
  navigation: {
    show: boolean;
    hoverNav: boolean;
    listing: unknown;
    currentIndex: number;
    previousItem: unknown;
    nextItem: unknown;
    previousLink: string;
    nextLink: string;
    previousRaw: string;
    nextRaw: string;
    timeout: ReturnType<typeof setTimeout> | null;
    enabled: boolean;
    isTransitioning: boolean;
    transitionStartTime: number | null;
    gestureHint: 'previous' | 'next' | 'close' | null;
    gestureHintCommitReady: boolean;
    gestureHintFlashClose: boolean;
    sorting: { by: string; asc: boolean } | null;
  };
  playbackQueue: {
    queue: unknown[];
    currentIndex: number;
    mode: 'single' | 'sequential' | 'shuffle';
    isPlaying: boolean;
    loop: 'off' | 'all' | 'single';
    shouldTogglePlayPause?: boolean;
  };
  notificationHistory: unknown[];
  sidebar: {
    width: number;
    mode: string;
    isResizing: boolean;
    minWidth: number;
    maxWidth: number;
  };
}
