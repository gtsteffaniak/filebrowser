import { markRaw, reactive } from 'vue';
import { detectLocale } from "@/i18n/index.ts";
import { globalVars } from "@/utils/config/constants.ts";
import { normalizeDarkMode, systemPrefersDark } from "@/utils/ui/theme.ts";
import type { NotificationHistoryEntry } from "@/notify/message.ts";
import type { StoreState } from "./types.ts";

export const state: StoreState = reactive({
  disableEventThemes: eventTheme(),
  systemDark: systemPrefersDark(),
  tooltip: {
    show: false,
    content: "",
    component: null,
    componentProps: null,
    x: 0,
    y: 0,
    pointerEvents: false,
    width: null,
  },
  previousHistoryItem: {
    name: "",
    source: "",
    path: "",
    isShare: false,
  },
  contextMenuHasItems: false,
  deletedItem: false,
  pendingHighlight: null, // path, source of the item to select
  searchResults: null, // last quick/adv search results
  showOverflowMenu: false,
  sessionId: "",
  isSafari: /^((?!chrome|android).)*safari/i.test(navigator.userAgent),
  activeSettingsView: "",
  isSearchActive: false,
  showSidebar: false,
  displayPreferences: {},
  enforcedUserDefaults: {},
  /** Runtime media state shared by the player and general UI; null until loaded (logged-in users only). */
  mediaSettings: null,
  sidebarLinkDefaultsPolicy: { items: [] },
  toolAccessDefaultsPolicy: { items: [] },
  shareDefaultsPolicy: { values: {}, enforced: {} },
  themeCatalog: { system: [], mine: [], quota: { limit: 5, used: 0, disabled: false, canCreate: true } },
  themeStudioSplitPercent: Number(sessionStorage.getItem("themeStudioSplitPercent")) >= 20 && Number(sessionStorage.getItem("themeStudioSplitPercent")) <= 80
    ? Number(sessionStorage.getItem("themeStudioSplitPercent"))
    : 50,
  themeStudio: {
    activeThemeId: null,
    dirty: false,
  },
  editor: {
    dirty: false,
    saveHandler: null,
    jsonFormatted: false,
    stats: {
      lines: 0,
      words: 0,
      chars: 0,
    },
    fontSize: Number.parseInt(localStorage.getItem('editorFontSize') ?? '', 10) || 14,
    markdownSplitView: loadMarkdownSplitView(),
    scrollRatio: 0,
    scrollSource: null,
    scrollPath: "", // if the path differs to always start at the top of the file
  },
  realtimeActive: undefined,
  realtimeDownCount: 0,
  popupPreviewSourceInfo: null, // { source, path, size, url, modified } - set by Icon when hovering
  sources: {
    current: "",
    count: 1,
    hasSourceInfo: false,
    info: {},
  },
  user: {
    preview: {
      audio: true,
      video: true,
      image: true,
      popup: true,
      models: true,
    },
    loginType: "",
    username: "",
    quickDownloadEnabled: false,
    gallerySize: 3,
    singleClick: false,
    stickySidebar: stickyStartup(),
    hideFilesInTree: false,
    deleteAfterArchive: true,
    locale: detectLocale(), // Default to the locale from moment
    viewMode: 'normal', // Default to mosaic view
    showHidden: false, // Default to false, assuming this is a boolean
    promptRightCloseButton: false, // to show the prompts close button on the right
    newFileTemplate: [], // custom filenames that will be used as template for new files
    scopes: [],
    permissions: {}, // Default to an empty object for permissions
    darkMode: normalizeDarkMode(globalVars.darkMode),
    disableSettings: false,
    debugOffice: false, // Debug mode for OnlyOffice integration
    preferEditorForMarkdown: false,
    preferEditorForHtml: false,
    hideFileExt: "",   // files with certain extensions to hide in UI
    profile: { // Example of additional user properties
      username: '', // Default to an empty string
      email: '', // Default to an empty string
      avatarUrl: '' // Default to an empty string
    },
    fileLoading: {
      maxConcurrentUpload: 3,
      uploadChunkSizeMb: 5,
      uploadStallTimeoutSeconds: 10,
      clearAll: false,
      preserveModTime: false
    }
  },
  req: {
    sorting: {
      by: 'name', // Initial sorting field
      asc: true,  // Initial sorting order
    },
    items: [],
    numDirs: 0,
    numFiles: 0,
  },
  listing: {
    category: "folders",
    letter: "A",
    scrolling: false,
    scrollRatio: 0,
    listingScrollTop: 0,
  },
  previewRaw: "",
  pickerSorting: loadPickerSorting(),
  clipboard: {
    key: "",
    items: [],
  },
  sharePassword: "",
  loading: {}, // map of loadType -> true, see mutations.setLoading
  reload: false,
  selected: markRaw([]),
  lastSelectedIndex: null,
  multiple: false,
  upload: {
    isUploading: false,
  },
  prompts: [],
  promptIdCounter: 0,
  route: {},
  settings: null,
  navigation: {
    show: false,
    hoverNav: false,
    listing: null,
    currentIndex: -1,
    previousItem: null,
    nextItem: null,
    previousLink: "",
    nextLink: "",
    previousRaw: "",
    nextRaw: "",
    timeout: null,
    enabled: false,
    isTransitioning: false,
    transitionStartTime: null,
    /** Drives nextPrevious nav buttons during image/video swipe gestures */
    gestureHint: null,
    gestureHintCommitReady: false,
    gestureHintFlashClose: false,
    sorting: null,
  },
  playbackQueue: loadPlaybackQueue(),
  shareInfo: {
    isShare: false,
    disableThumbnails: false,
    hash: "",
    token: "",
    subPath: "",
    passwordValid: false,
    enforceDarkLightMode: "",
    disableSidebar: false,
    isValid: true,
    shareType: "",
    title: "",
    description: "",
  },
  notificationHistory: loadNotificationHistory(), // Session-based notification history (persists across refreshes)
  sidebar: {
    width: getSidebarWidth(), // in em
    mode: getSidebarMode(),
    isResizing: false,
    minWidth: 17, // in em
    maxWidth: 48, // in em
  },
});

/** Load notification history from sessionStorage */
function loadNotificationHistory(): NotificationHistoryEntry[] {
  try {
    const stored = sessionStorage.getItem('notificationHistory');
    const parsed: unknown = stored ? JSON.parse(stored) : [];
    return Array.isArray(parsed) ? (parsed as NotificationHistoryEntry[]) : [];
  } catch (error) {
    console.error('Failed to load notification history:', error);
    return [];
  }
}

function loadMarkdownSplitView() {
  return sessionStorage.getItem("markdownSplitView") === "true";
}

/**
 * Load sidebar width from localStorage or use default size
 * @returns {number}
 */
function getSidebarWidth() {
  const savedWidth = localStorage.getItem("sidebarWidth");
  return savedWidth ? Number.parseFloat(savedWidth) : 20; // 20em
}

function getSidebarMode() {
  const savedMode = localStorage.getItem('sidebarMode');
  return savedMode === 'navigation' ? 'navigation' : 'links'; // default 'links'
}

function stickyStartup() {
  const stickyStatus = localStorage.getItem("stickySidebar");
  return stickyStatus === "true"
}

function eventTheme() {
  const disableEventThemes = localStorage.getItem("disableEventThemes");
  return disableEventThemes === "true"
}

function normalizePlaybackMode(mode: unknown): 'single' | 'sequential' | 'shuffle' {
  if (mode === 'sequential' || mode === 'shuffle' || mode === 'single') {
    return mode;
  }
  return 'single';
}

/**
 * Loads the destination picker sort preference from localStorage.
 * @returns {{ by: string, asc: boolean } | null} The saved sort config, or null if unset/invalid
 */
function loadPickerSorting() {
  try {
    const stored = localStorage.getItem("pickerSorting");
    if (!stored) return null;
    const parsed: { by?: string; asc?: boolean } | null = JSON.parse(stored);
    if (
      parsed &&
      typeof parsed.by === "string" &&
      ["name", "size", "modified"].includes(parsed.by) &&
      typeof parsed.asc === "boolean"
    ) {
      return { by: parsed.by, asc: parsed.asc };
    }
  } catch (error) {
    console.error('Failed to load picker sorting:', error);
  }
  return null;
}

/**
 * Loads playback queue from localStorage.
 * @returns {Object} The playback queue state
 *   @property {Array}  queue          - Array of media items
 *   @property {number} currentIndex   - Index of the currently playing item, or -1
 *   @property {string} mode           - 'single' | 'sequential' | 'shuffle'
 *   @property {boolean} isPlaying     - False on load
 *   @property {string} loop           - 'off' | 'all' | 'single'
 */
function loadPlaybackQueue(): StoreState['playbackQueue'] {
  const fallback: StoreState['playbackQueue'] = { queue: [], currentIndex: -1, mode: 'single', isPlaying: false, loop: 'off' };
  try {
    const storedQueue = sessionStorage.getItem('playbackQueue');
    if (!storedQueue) return fallback;
    const playback: Partial<Record<keyof StoreState['playbackQueue'], unknown>> = JSON.parse(storedQueue);
    if (Array.isArray(playback.queue) && typeof playback.currentIndex === 'number' && typeof playback.mode === 'string') {
      const loop = playback.loop === 'all' || playback.loop === 'single' ? playback.loop : 'off';
      return {
        queue: playback.queue,
        currentIndex: playback.currentIndex,
        mode: normalizePlaybackMode(playback.mode),
        isPlaying: false,
        loop,
      };
    }
  } catch (_) { /* ignore */ }
  return fallback;
}
