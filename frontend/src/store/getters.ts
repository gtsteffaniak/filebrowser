import { computed } from "vue";
import { detectLocale } from "@/i18n/index.ts";
import { mutations } from "./mutations.ts";
import { state } from "./state.ts";
import { url } from "@/utils/index.ts";
import { globalVars, previewViews, tools } from "@/utils/constants.ts";
import { hasToolAccess, toolIdFromPath } from "@/utils/toolAccess.js";
import { getFileExtension } from '@/utils/files.js';
import { getTypeInfo, isHtmlMimeType, isRichTextPreviewMimeType } from "@/utils/mimetype.js";
import { formatTimestamp, fromNow } from "@/utils/moment.ts";
import { getNestedProperty, getObjectProperty } from '@/utils/object.js';
import { buildItemUrl, removeLeadingSlash, removePrefix } from '@/utils/url.js';
import { defaultDarkMode, normalizeDarkMode, resolveDarkMode } from "@/utils/theme.js";
import { isMobileLayout } from '@/utils/viewport.js';
import type { DisplayPreference, FileListItem, fileListItemIndex } from "./types.ts";

export interface PreviewPerms {
  audio: boolean;
  video: boolean;
  image: boolean;
  office: boolean;
  folder: boolean;
  popup: boolean;
  models: boolean;
  motionVideoPreview: boolean;
  disableHideSidebar: boolean;
  autoplayMedia: boolean;
  showHidden: boolean;
}

// previewPerms gets called lot of times per file, we computute it once and
// cache it to avoid allocating a new object it will recompute when the route or permission change
const previewPermsComputed = computed<Readonly<PreviewPerms>>(() => {
  const preview = state.user?.preview;
  const isShare = getters.isShare();
  return {
    audio: preview?.audio ?? true,
    video: preview?.video ?? true,
    image: preview?.image ?? true,
    office: preview?.office ?? true,
    folder: preview?.folder ?? true,
    popup: preview?.popup ?? true,
    models: preview?.models ?? true,
    motionVideoPreview: preview?.motionVideoPreview ?? false,
    disableHideSidebar: preview?.disableHideSidebar ?? false,
    autoplayMedia: preview?.autoplayMedia ?? true,
    showHidden: isShare ? (state.shareInfo?.showHidden !== undefined ? state.shareInfo?.showHidden : false) : false,
  };
});

export const getters = {
  displayPreferenceFor: (source: string, path: string): DisplayPreference | null => {
    const sourceKey = getters.isShare() ? getters.currentHash() : source;
    if (!sourceKey || !path) {
      return null;
    }
    return (getNestedProperty(state.displayPreferences, sourceKey, path) as DisplayPreference) || null;
  },
  eventThemeAvailable: () => {
    if (getters.isShare() || !globalVars.eventBasedThemes) {
      return "";
    }
    // october 9th to 31st available in the theme dropdown to change freely
    const now = new Date();
    if (now.getMonth() === 9 && now.getDate() >= 9) {
      return "halloween";
    }
    return "";
  },
  autoEventTheme: () => {
    if (getters.isShare() || !globalVars.eventBasedThemes) {
      return "";
    }
    const now = new Date();
    if (now.getMonth() === 9 && now.getDate() === 31) {
      return "halloween";
    }
    return "";
  },
  eventTheme: () => {
    if (state.disableEventThemes) {
      return "";
    }
    if (getters.autoEventTheme()) {
      return "halloween";
    }
    if (
      getters.eventThemeAvailable() === "halloween" &&
      localStorage.getItem("eventThemeOptIn") === "halloween"
    ) {
      return "halloween";
    }
    return "";
  },
  getTime: (timestamp: string) => {
    if (state.user?.dateFormat) {
      // Truncate the fractional seconds to 3 digits (milliseconds)
      const sanitizedString = timestamp.replace(/\.\d+/, match =>
        match.slice(0, 4)
      )
      // Parse the sanitized string into a Date object
      const date = new Date(sanitizedString)
      return formatTimestamp(date, state.user?.locale)
    }
    return fromNow(timestamp, state.user?.locale)
  },
  isPreviewView: () => {
    const cv = getters.currentView()
    return previewViews.includes(cv)
  },
  isScrollable: () => {
    if (getters.currentView() === 'markdownViewer') {
      return !isHtmlMimeType(state.req?.type);
    }
    return !getters.isPreviewView();
  },
  displayPreference: () => {
    let source = state.sources.current;
    if (getters.isShare()) {
      source = getters.currentHash();
    }
    let path = state.route.path ?? "";

    if (state.req.type && state.req.type !== "directory") {
      path = path.slice(0, path.lastIndexOf("/") + 1) || "/";
    }

    return getters.displayPreferenceFor(source, path);
  },
  viewModeChangeLocked: () => {
    if (getters.isAdmin()) {
      return false;
    }
    if (state.enforcedUserDefaults?.listing?.viewMode) {
      return true;
    }
    if (getters.isShare()) {
      const shareView = String(state.shareInfo?.viewMode ?? "").trim();
      if (shareView !== "") {
        return true;
      }
    }
    return false;
  },
  viewMode: () => {
    if (!state.user || state.user?.username === "") {
      return "normal";
    }
    const isShare = getters.isShare();
    const displayPref = getters.displayPreference();
    // Priority 1: If there's a saved display preference for this specific share/path, use it
    if (displayPref?.viewMode) {
      return displayPref.viewMode;
    }
    // Priority 2: If it's a share and shareInfo.viewMode is set, use that as the default
    if (isShare && state.shareInfo?.viewMode) {
      return state.shareInfo.viewMode;
    }
    // Priority 3: Use user's default viewMode
    return state.user?.viewMode || "normal";
  },
  sorting: () => {
    const sorting = getters.displayPreference()?.sorting || state.user?.sorting || { by: "name", asc: true };
    if ((sorting.by === "kind" && !state.user?.showTypeColumn) ||
        (sorting.by === "created" && !state.user?.showCreationDateColumn)) {
      return { by: "name", asc: sorting.asc };
    }
    return sorting;
  },
  /** Sort used by nextPrevious and quick jump */
  navigationSorting: () => {
    const searchSorting = getters.searchNavigationItems(state.req) ? state.searchResults?.sorting : undefined;
    return state.navigation.sorting || searchSorting || getters.sorting();
  },
  searchNavigationItems: (item: Partial<FileListItem>) => {
    const items = state.searchResults?.items;
    if (!state.previousHistoryItem?.returnTo || !items?.length) {
      return null;
    }
    if (!item) return null;
    return items.some((i) => url.isSameItem(i, item)) ? items : null;
  },
  /** Sort config for destination picker dialogs (copy/move/archive), independent of the main listing sort. */
  pickerSorting: () => {
    return state.pickerSorting || { by: "name", asc: true };
  },
  previewType: () => getTypeInfo(state.req.type).simpleType,
  /** Audio/video preview uses folder listing nav links unless a multi-item playback queue is active. */
  isPreviewPlaybackQueueNavMode: () => {
    const previewType = getters.previewType();
    const isMediaView = previewType === 'audio' || previewType === 'video';
    const mode = state.playbackQueue.mode || 'single';
    const queueLength = state.playbackQueue.queue.length || 0;
    return (
      isMediaView &&
      mode !== 'single' &&
      queueLength > 1
    );
  },
  playbackQueueCanGoPrevious: () => {
    const queue = state.playbackQueue.queue;
    const currentIndex = state.playbackQueue.currentIndex ?? -1;
    const loop = state.playbackQueue.loop || 'off';
    if (queue.length <= 1 || currentIndex < 0) {
      return false;
    }
    if (currentIndex === 0 && loop !== 'all') {
      return false;
    }
    return true;
  },
  playbackQueueCanGoNext: () => {
    const queue = state.playbackQueue.queue;
    const currentIndex = state.playbackQueue.currentIndex ?? -1;
    const loop = state.playbackQueue.loop || 'off';
    if (queue.length <= 1 || currentIndex < 0) {
      return false;
    }
    if (currentIndex >= queue.length - 1 && loop !== 'all') {
      return false;
    }
    return true;
  },
  isCardView: () =>
    getters.viewMode() === 'gallery' ||
    getters.viewMode() === 'normal' ||
    getters.viewMode() === 'icons',
  currentHash: () => state.shareInfo?.hash,
  isMobile: () => isMobileLayout.value,
  isLoading: () => Object.keys(state.loading).length > 0,
  isSettings: () => getters.currentView() === 'settings',
  isDarkMode: () => {
    if (state.shareInfo?.enforceDarkLightMode === "dark") {
      return true
    }
    if (state.shareInfo?.enforceDarkLightMode === "light") {
      return false
    }
    if (!getters.isLoggedIn()) {
      // Public shares honor an initialized anonymous preference so the sidebar
      // toggle reaches the document. Login and other logged-out routes, and a
      // share whose user or darkMode preference is not ready yet, stay on the
      // configured default.
      const sharePreference = getters.isShare() ? state.user?.darkMode : undefined
      if (sharePreference !== undefined && sharePreference !== null) {
        return resolveDarkMode(sharePreference, defaultDarkMode(state.systemDark), state.systemDark)
      }
      return defaultDarkMode(state.systemDark)
    }
    return resolveDarkMode(state.user.darkMode, defaultDarkMode(state.systemDark), state.systemDark)
  },
  isLoggedIn: () => {
    if (state.user === null) {
      return false
    }
    if (state.user.locale === undefined || state.user.locale === null) {
      let savedLocale = localStorage.getItem('userLocale')
      if (!savedLocale) {
        savedLocale = detectLocale()
      }
      void mutations.updateCurrentUser({ locale: savedLocale })
    }
    if (globalVars.noAuth) {
      return true
    }
    if (
      state.user !== null &&
      state.user?.username !== '' &&
      state.user?.username !== 'anonymous'
    ) {
      return true
    }
    return false
  },
  isAdmin: () => state.user.permissions?.admin === true,
  isFiles: () => (state.route.path ?? '').startsWith('/files'),
  isListing: () => getters.isFiles() || (getters.isShare() && state.req.type === 'directory'),
  selectedCount: () =>
    Array.isArray(state.selected) ? state.selected.length : 0,
  getFirstSelected: () => {
    const first = state.selected[0];
    return typeof first === 'number' ? state.req.items[first] : first;
  },
  isSingleFileSelected: () =>
    getters.selectedCount() === 1 &&
    getters.getFirstSelected()?.type !== 'directory',
  selectedDownloadUrl () {
    if (!state.selected || state.selected.length === 0) return "";

    if (state.isSearchActive) {
      const first = state.selected[0] as FileListItem;
      return buildItemUrl(first.source, first.path)
    }
    const first = state.selected[0] as number;
    const item = state.req.items[first];
    return item ? buildItemUrl(item.source, item.path) : "";
  },
  reqNumDirs: () => {
    let dirCount = 0
    if (!state.req.items) {
      return 0
    }
    for (const item of state.req.items) {
      // Check if the item is a directory
      if (item.type === 'directory') {
        // Otherwise, count this directory
        dirCount++
      }
    }
    // Return the directory count
    return dirCount
  },
  reqNumFiles: () => {
    let fileCount = 0
    if (!state.req.items) {
      return 0
    }
    for (const item of state.req.items) {
      // Check if the item is a directory
      if (item.type !== 'directory') {
        // Otherwise, count this directory
        fileCount++
      }
    }
    // Return the directory count
    return fileCount
  },
  reqItems: () => {
    if (state.user === null) return { pinned: [], dirs: [], files: [] };
    const pinned: fileListItemIndex[] = [];
    const dirs: fileListItemIndex[] = [];
    const files: fileListItemIndex[] = [];
    if (!state.req?.items) return { pinned, dirs, files };

    for (const item of state.req.items as fileListItemIndex[]) {
      if (item.pinned) {
        pinned.push(item);
        continue;
      }
      if (item.type === 'directory') {
        dirs.push(item);
      } else {
        files.push(item);
      }
    }
    return { pinned, dirs, files };
  },
  hasDuration: () => {
    const items = state.req?.items;
    if (!Array.isArray(items)) return false;
    return items.some((item: FileListItem) => item.type !== 'directory' && !!item.metadata?.duration);
  },
  isSidebarVisible: () => {
    if (globalVars.disableSidebar || getters.isInvalidShare()) {
      return false
    }
    const cv = getters.currentView()
    if (cv === 'onlyOfficeEditor' || cv === 'wopiEditor') {
      return false
    }
    let visible = (state.showSidebar || getters.isStickySidebar())
    if (getters.currentPromptName() && !getters.isStickySidebar()) {
      visible = false
    }
    // The slideshow hides the sidebar like preview views do, unless the user chose "always show sidebar".
    const hidesSidebar = previewViews.includes(cv) || cv === 'slideshow';
    if (hidesSidebar && !getters.previewPerms().disableHideSidebar) {
      visible = false
    }
    if (state.shareInfo?.singleFileShare) {
      visible = state.showSidebar
    }
    return visible
  },
  sidebarWidth: () => state.sidebar.width,
  sidebarMode: () => state.sidebar.mode,
  isStickySidebar: () => {
    let sticky = state.user?.stickySidebar
    const currentView = getters.currentView()
    if (currentView === 'settings') {
      sticky = true
    }
    if (currentView === '' && !getters.isLoading()) {
      sticky = true
    }
    if (getters.isMobile()) {
      sticky = false
    }
    return sticky
  },
  showOverlay: () => {
    const hasPrompt =
      getters.currentPrompt() !== null && getters.currentPromptName() !== 'more'
    const showForSidebar =
      getters.isSidebarVisible() && !getters.isStickySidebar()
    return hasPrompt || showForSidebar || state.isSearchActive
  },
  showBreadCrumbs: () => {
    return getters.currentView() === 'listingView'
  },
  routePath: (trimModifier = '') => {
    return removePrefix(state.route.path, trimModifier)
  },
  shareHash: () => {
    if (!(state.route.path ?? '').startsWith('/public/share')) {
      return ""
    }
    const urlPath = getters.routePath('/public/share')
    const urlPathParts = urlPath.split('/')
    if (urlPathParts.length < 1) {
      return ""
    }
    return urlPathParts[1]
  },
  sharePathBase: () => {
    return `/public/share/${getters.shareHash()}/`
  },
  getSharePath: (subPath = "") => {
    if (!(state.route.path ?? '').startsWith('/public/share')) {
      return ""
    }
    let urlPath = getters.routePath('/public/share')
    if (urlPath === "/" || urlPath === "") {
      return "";
    }
    // remove hash from path and decode each part
    const parts = urlPath.split('/').slice(2);
    urlPath = parts.map((part: string) => decodeURIComponent(part)).join('/')
    if (subPath !== "") {
      urlPath = url.joinPath(urlPath, removeLeadingSlash(subPath))
    }
    return urlPath
  },
  isShare: () => {
    return getters.shareHash() !== ""
  },
  currentView: (): string => {
    if (state.navigation.isTransitioning) return 'loading';
    const pathname = getters.routePath();
    if (!state.user || state.user?.username === "") return 'login';
    if (pathname.startsWith(`/settings`)) return 'settings';
    if (pathname.startsWith(`/tools`)) return 'tools';

    if (state.req.type !== undefined) {
      const reqName = state.req.name ?? "";
      if (getters.viewingDisabled(reqName)) return 'preview';
      if (state.req.type === 'directory') {
        // ?slideshow=1 on a folder shows the fullscreen slideshow view.
        const query = state.route?.query as Record<string, string | undefined> | undefined;
        return query?.slideshow === '1' ? 'slideshow' : 'listingView';
      }
      if (getters.hasOfficeEditor(state.req) && !getters.officeViewerFirst()) {
        return getters.isWopiFile(reqName) && !getters.isShare() ? 'wopiEditor' : 'onlyOfficeEditor';
      }
      if (getTypeInfo(state.req.type).simpleType === '3d-model') return 'threeJsViewer';

      if ('content' in state.req && isRichTextPreviewMimeType(state.req.type)) {
        const hash = window.location.hash;
        const isHtml = isHtmlMimeType(state.req.type);
        const preferEditor = isHtml ? state.user.preferEditorForHtml : state.user.preferEditorForMarkdown;
        const isMarkdown = state.req.type === 'text/markdown' || state.req.type === 'text/x-markdown';

        const canEdit = getters.sourcePermissions().modify || (getters.isShare() && state.shareInfo?.allowModify);
        if (isMarkdown && state.editor.markdownSplitView && !getters.isMobile() && canEdit) {
          return 'editor';
        }
        switch (hash) {
          case '#edit': return canEdit ? 'editor' : 'markdownViewer';
          case '#preview': return 'markdownViewer';
        }
        if ((isMarkdown || isHtml) && preferEditor && canEdit) return 'editor';
        return 'markdownViewer';
      }

      // An empty office file (preferViewerForOffice) has nothing to view, and would
      // pass the backend's text check: the preview says it is empty. Real text in a
      // file with an office extension still opens as text.
      if (state.req.size === 0 && getters.hasOfficeEditor(state.req)) return 'preview';
      if ('content' in state.req) return 'editor';
      if (state.req.type.startsWith('application/epub')) return 'epubViewer';
      if (state.req.type.startsWith('application/vnd.openxmlformats-officedocument.wordprocessingml.document')) return 'docViewer';
      return 'preview';
    }
    return 'listingView';
  },
  progress: () => {
    // Check if state.upload is defined and valid
    if (
      !state.upload ||
      !Array.isArray(state.upload.progress) ||
      !Array.isArray(state.upload.sizes)
    ) {
      return 0
    }

    // Handle cases where progress or sizes arrays might be empty
    if (state.upload.progress.length === 0 || state.upload.sizes.length === 0) {
      return 0
    }

    // Calculate totalSize
    const totalSize = state.upload.sizes.reduce((a, b) => a + b, 0)

    // Calculate sum of progress
    const sum = state.upload.progress.reduce((acc, val) => acc + val, 0)

    // Return progress as a percentage
    return Math.ceil((sum / totalSize) * 100)
  },
  filesInUploadCount: () => {
    const uploadsCount = Object.keys(state.upload.uploads || {}).length
    const queueCount = state.upload.queue?.length || 0
    return uploadsCount + queueCount
  },
  currentPrompt: () => {
    // Ensure state.prompts is an array
    if (!Array.isArray(state.prompts)) {
      return null
    }
    if (state.prompts.length === 0) {
      return null
    }
    return state.prompts.at(-1)
  },
  currentPromptName: () => {
    // Ensure state.prompts is an array
    if (!Array.isArray(state.prompts) || state.prompts.length === 0) {
      return ""
    }
    // Check if the name property is a string
    const lastPrompt = state.prompts.at(-1) as { name?: string };
    if (typeof lastPrompt?.name !== 'string') {
      return ""
    }
    return lastPrompt.name
  },
  isUploading: () => state.upload.isUploading,
  filesInUpload: () => {
    // Ensure state.upload.uploads is an object and state.upload.sizes is an array
    if (
      typeof state.upload.uploads !== 'object' ||
      !Array.isArray(state.upload.sizes)
    ) {
      return []
    }

    const files = []

    for (const index of Object.keys(state.upload.uploads)) {
      const upload = getObjectProperty(state.upload.uploads, index) as
        { id: string | number; type: string; file: { name: string; type: string } } | undefined
      if (!upload) continue
      const id = upload.id
      const type = upload.type
      const name = upload.file.name
      const size = (getObjectProperty(state.upload.sizes, id) as number | undefined) ?? 0 // Default to 0 if size is undefined
      const isDir = upload.file.type === 'directory'
      const loaded = (getObjectProperty(state.upload.progress, id) as number | undefined) || 0 // Default to 0 if progress is undefined
      const safeSize = size > 0 ? size : 1
      const progress = isDir
        ? 100
        : Math.ceil((loaded / safeSize) * 100)
      files.push({
        id,
        name,
        progress,
        type,
        isDir
      })
    }
    return files.sort((a, b) => a.progress - b.progress)
  },
  fileViewingDisabled: (filename: string) => {
    if (getters.isShare()) {
      if (state.shareInfo?.disableFileViewer || state.shareInfo?.shareType === "upload") {
        return true
      }
    } else {
      if (!getters.sourcePermissions().view) {
        return true
      }
    }
    const ext = ` ${getFileExtension(filename)}`;
    if (state.user.disableViewingExt) {
      const disabledExts = ` ${state.user.disableViewingExt.toLowerCase()}`;
      if (disabledExts.includes(ext.toLowerCase())) {
        return true
      }
    }
    return false
  },
  // isWopiFile reports whether a file opens in the WOPI editor: the office
  // editor is Collabora, its discovery declares the extension, and the user
  // has not disabled office viewing for it.
  isWopiFile: (filename: string) => {
    if (globalVars.officeProduct !== 'collabora') return false
    const name = filename || ''
    const dot = name.lastIndexOf('.')
    if (dot === -1) return false
    const ext = name.slice(dot + 1).toLowerCase()
    const extensions: Record<string, string> = globalVars.officeExtensions || {}
    if (!Object.hasOwn(extensions, ext)) return false
    return !getters.officeViewingDisabled(name)
  },
  // hasOfficeEditor reports whether a file can open in an office editor:
  // Collabora (WOPI, not in shares) or OnlyOffice.
  hasOfficeEditor: (fileInfo: { name?: string; onlyOfficeId?: string }) => {
    const name = fileInfo.name ?? "";
    if (getters.isWopiFile(name) && !getters.isShare()) return true
    return !!fileInfo.onlyOfficeId && !getters.officeViewingDisabled(name)
  },
  // officeViewerFirst: the user prefers to open office files in the built-in
  // viewer; "#edit" in the URL (the Edit action) still opens the editor.
  officeViewerFirst: () => !!state.user?.preferViewerForOffice && window.location.hash !== '#edit',
  // viewingDisabled: the user's disableViewingExt lists this file's type, so it always
  // opens in the plain preview (no viewer or editor, "#edit" included).
  viewingDisabled: (filename: string) => {
    const ext = `.${filename.split(".").pop()?.toLowerCase() ?? ""}`;
    return !!state.user?.disableViewingExt?.includes(ext);
  },
  officeViewingDisabled: (filename: string) => {
    const ext = ` ${getFileExtension(filename)}`;
    const disabledList = state.user.disableOnlyOfficeExt || ''
    if (disabledList === '*') {
      return true
    }
    if (disabledList !== '') {
      const disabledExts = ` ${disabledList.toLowerCase()}`;
      if (disabledExts.includes(ext.toLowerCase())) {
        return true
      }
    }
    return false
  },
  shouldFetchFileContent: (fileInfo: { name: string; source?: string; onlyOfficeId?: string }) => {
    if (getters.fileViewingDisabled(fileInfo.name)) return false
    if (getters.hasOfficeEditor(fileInfo) && !getters.officeViewerFirst()) return false
    if (!getters.sourcePermissions(fileInfo.source).download) return false
    return true
  },
  anonymous: () => {
    return {
      id: 0,
      username: "anonymous",
      locale: detectLocale(),
      sorting: {
        by: "name",
        asc: true
      },
      viewMode: "normal",
      singleClick: globalVars.singleClick === true,
      quickDownload: false,
      gallerySize: 5,
      permissions: {
        share: false,
        modify: false,
        api: false,
        admin: false,
        realtime: false
      },
      preview: {
        video: true,
        audio: true,
        image: true,
        popup: true,
        models: true,
        autoplayMedia: true,
      },
      disableSettings: true,
      disableQuickToggles: false,
      disableSearchOptions: false,
      deleteWithoutConfirming: false,
      promptRightCloseButton: false,
      deleteAfterArchive: true,
      stickySidebar: true,
      hideFilesInTree: false,
      // Keep the raw preference ("auto" stays "auto") so isDarkMode re-resolves
      // it against the system on every read; storing the resolved boolean would
      // freeze the theme at page load for public shares.
      darkMode: normalizeDarkMode(globalVars.darkMode),
      dateFormat: false,
      disableViewingExt: "",
      disableOfficePreviewExt: "",
      disablePreviewExt: "",
      preferEditorForMarkdown: false,
      preferEditorForHtml: false,
      preferViewerForOffice: false,
      fileLoading: {
        maxConcurrent: 1,
        chunkSizeMb: 5,
      }
    }
  },
  multibuttonState: () => {
    const cv = getters.currentView()
    const isSidebarVisible = getters.isSidebarVisible()
    if (isSidebarVisible) {
      if (cv === "tools") {
        if (state.user.stickySidebar) {
          return "menu";
        }
        return "back";
      }
      if (cv === "settings") {
        if (getters.isMobile()) {
          return "back";
        }
        return "close";
      }
      if (getters.isMobile()) {
        return "back";
      }
      if (cv === "listingView" || state.shareInfo?.singleFileShare) {
        if (state.user?.stickySidebar) {
          return "menu";
        }
        return "back";
      }
      return "close";
    }
    if (cv === "tools") {
      return "menu";
    }
    if (state.shareInfo?.singleFileShare) {
      return "menu";
    }
    if (cv === "settings") {
      if (getters.isMobile()) {
        return "menu";
      }
    }
    if (cv === "listingView") {
      return "menu";
    }
    return "close";
  },
  isInvalidShare: () => {
    return getters.shareHash() !== "" && state.shareInfo.hash === "" && globalVars.shareHash === "";
  },
  isValidShare: () => {
    return getters.shareHash() !== "" && (state.shareInfo.hash !== "" || globalVars.shareHash !== "");
  },
  currentTool: () => {
    if (getters.currentView() !== "tools") {
      return null;
    }
    const tool = tools().find(t => t.path === state.route.path);
    if (!tool) {
      return null;
    }
    const toolId = tool.id || toolIdFromPath(tool.path);
    if (toolId && !hasToolAccess(toolId)) {
      return null;
    }
    return tool;
  },
  isEditorOrMarkdownView: () => {
    const view = getters.currentView();
    if (view === 'markdownViewer') {
      return !isHtmlMimeType(state.req?.type);
    }
    return view === 'editor';
  },
  canSplitView: () => {
    if (getters.isMobile()) return false;
    if (!state.req || !('content' in state.req)) return false;
    const canEdit = getters.sourcePermissions().modify || (getters.isShare() && state.shareInfo?.allowModify);
    if (!canEdit) return false;
    return state.req.type === 'text/markdown' || state.req.type === 'text/x-markdown';
  },
  isSplitViewActive: () => {
    return state.editor.markdownSplitView && getters.canSplitView();
  },
  showSplitViewToggle: () => {
    return getters.canSplitView() && getters.isEditorOrMarkdownView() &&
      (getters.isSplitViewActive() || getters.sourcePermissions().modify);
  },
  showStatusBar: () => {
    if (getters.isShare() && state.shareInfo.shareType === "upload") {
      return false;
    }
    return (
      getters.currentView() === "listingView" ||
      getters.isEditorOrMarkdownView() ||
      getters.currentTool()?.component === "AdvancedSearch"
    );
  },
  showGallerySizeSlider: () => {
    return (
      getters.currentView() === "listingView" ||
      getters.currentTool()?.component === "AdvancedSearch"
    );
  },
  globalPermissions: () => {
    if (getters.isShare()) {
      return {
        share: false,
        admin: false,
        api: false,
        realtime: false,
        archive: false,
      };
    }
    const globalPerms = state.user?.permissions ?? {};
    return {
      share: !!(globalPerms.share || globalPerms.admin),
      admin: !!globalPerms.admin,
      api: !!globalPerms.api,
      realtime: !!globalPerms.realtime,
      archive: !!globalPerms.archive,
    };
  },
  sourcePermissions: (source?: string) => {
    if (getters.isShare()) {
      return {
        view: !state.shareInfo?.disableFileViewer,
        modify: !!state.shareInfo?.allowModify,
        create: !!state.shareInfo?.allowCreate,
        delete: !!state.shareInfo?.allowDelete,
        download: !state.shareInfo?.disableDownload,
      };
    }
    const activeSource =
      source ?? state.req?.source ?? state.sources?.current ?? "";
    const denyFile = {
      view: false,
      download: false,
      modify: false,
      create: false,
      delete: false,
    };
    if ((globalVars.devMode || globalVars.playwrightTest) && activeSource === 'mockData') {
      return {
        view: true,
        download: false,
        modify: false,
        create: false,
        delete: false,
      };
    }
    if (!activeSource || !Array.isArray(state.user?.scopes)) {
      return denyFile;
    }
    const scopeEntry = state.user.scopes.find((entry) => entry?.name === activeSource);
    const permissions = scopeEntry?.permissions ?? denyFile;
    // The server refuses writes to a read-only source whatever the scope grants, so do not offer them.
    if (state.sources?.info?.[activeSource]?.readOnly) {
      return { ...permissions, modify: false, create: false, delete: false };
    }
    return permissions;
  },
  /** Whether the current user may create files/folders in the given source (share-aware). */
  canCreateInSource: (source: string) => {
    if (getters.isShare()) {
      return !!state.shareInfo?.allowCreate;
    }
    const activeSource = source ?? state.req?.source ?? state.sources?.current ?? "";
    return !!getters.sourcePermissions(activeSource)?.create;
  },
  apiTokenPermissionCaps: () => {
    const globalPerms = state.user?.permissions ?? {};
    return {
      admin: !!globalPerms.admin,
      api: !!globalPerms.api,
      share: !!globalPerms.share,
      realtime: !!globalPerms.realtime,
    };
  },
  previewPerms: (): Readonly<PreviewPerms> => previewPermsComputed.value,
};
