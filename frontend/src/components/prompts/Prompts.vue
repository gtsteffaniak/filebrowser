<template>
   <Teleport :to="fullscreenHost || 'body'" v-for="prompt in prompts" :key="`prompt-${prompt.id}`">
    <div
      ref="promptWindow"
      class="floating-window"
      data-interactive
      :class="{
        'is-dragging': isDragging(prompt.id),
        'is-resizing': resizingId === prompt.id,
        'prompt-behind': !isTopmost(prompt.id),
        'blocked': isBlocked(prompt),
        'prompt-open-flash': flashBorderIds[prompt.id],
        'editor-prompt': isEditorPrompt(prompt),
      }"
      @mousedown="makeTopPrompt(prompt.id)"
      @pointermove.stop
      @pointerup.stop
      @focusin.stop
      @contextmenu="isBlocked(prompt) && $event.preventDefault()"
      :style="{
        transform: `translate(calc(-50% + ${(dragOffsets[prompt.id]?.x || 0)}px), calc(-50% + ${(dragOffsets[prompt.id]?.y || 0)}px))`,
        width: sizes[prompt.id]?.width ? `${sizes[prompt.id].width}px` : null,
        height: sizes[prompt.id]?.height ? `${sizes[prompt.id].height}px` : null,
        maxWidth: sizes[prompt.id]?.width ? 'none' : null,
        maxHeight: sizes[prompt.id]?.height ? 'none' : null,
        zIndex: 5 + prompts.indexOf(prompt),
      }"
      :aria-label="`${prompt.name}-prompt`"
      :data-prompt-id="prompt.id"
      tabindex="-1"
    >
      <header
        class="prompt-taskbar"
        :class="{ 'is-dragging': isDragging(prompt.id), 'prompt-close-right': promptRightCloseButton }"
        @mousedown="onPointerDown($event, prompt.id, 'mouse')"
        @touchstart.passive="onPointerDown($event, prompt.id, 'touch')"
      >
        <button
          type="button"
          class="prompt-close"
          :aria-label="$t('general.close')"
          :title="$t('general.close')"
          :disabled="isBlocked(prompt)"
          @click.stop="closeTopPrompt(prompt.id)"
          @mousedown.stop
          @touchstart.stop
        >
          <i class="material-symbols">close</i>
        </button>
        <div class="prompt-taskbar-drag">
          <span class="prompt-title">{{ prompt?.props?.title || getDisplayTitle(prompt?.name) }}</span>
        </div>
        <svg
          class="prompt-resize-corner"
          :class="{ 'prompt-resize-corner-left': promptRightCloseButton }"
          width="24"
          height="24"
          viewBox="0 0 24 24"
          fill="none"
          xmlns="http://www.w3.org/2000/svg"
          @mousedown.stop="startResize($event, prompt.id, promptRightCloseButton ? 'top-left' : 'top-right')"
          @touchstart.stop="startResize($event, prompt.id, promptRightCloseButton ? 'top-left' : 'top-right')"
        >
          <template v-if="promptRightCloseButton">
            <line x1="12" y1="2" x2="2" y2="12" stroke="var(--divider)" stroke-width="2" stroke-linecap="round"/>
            <line x1="7" y1="2" x2="2" y2="7" stroke="var(--divider)" stroke-width="2" stroke-linecap="round"/>
          </template>
          <template v-else>
            <line x1="12" y1="2" x2="22" y2="12" stroke="var(--divider)" stroke-width="2" stroke-linecap="round"/>
            <line x1="17" y1="2" x2="22" y2="7" stroke="var(--divider)" stroke-width="2" stroke-linecap="round"/>
          </template>
        </svg>
      </header>
      <!-- Resize for prompts -->
      <div class="resize-handles">
        <div class="resize-handle resize-handle-top" @mousedown.stop="startResize($event, prompt.id, 'top')" @touchstart.stop="startResize($event, prompt.id, 'top')"></div>
        <div class="resize-handle resize-handle-bottom" @mousedown.stop="startResize($event, prompt.id, 'bottom')" @touchstart.stop="startResize($event, prompt.id, 'bottom')"></div>
        <div class="resize-handle resize-handle-left" @mousedown.stop="startResize($event, prompt.id, 'left')" @touchstart.stop="startResize($event, prompt.id, 'left')"></div>
        <div class="resize-handle resize-handle-right" @mousedown.stop="startResize($event, prompt.id, 'right')" @touchstart.stop="startResize($event, prompt.id, 'right')"></div>
        <div class="resize-handle resize-handle-top-left" @mousedown.stop="startResize($event, prompt.id, 'top-left')" @touchstart.stop="startResize($event, prompt.id, 'top-left')"></div>
        <div class="resize-handle resize-handle-top-right" @mousedown.stop="startResize($event, prompt.id, 'top-right')" @touchstart.stop="startResize($event, prompt.id, 'top-right')"></div>
        <div class="resize-handle resize-handle-bottom-left" @mousedown.stop="startResize($event, prompt.id, 'bottom-left')" @touchstart.stop="startResize($event, prompt.id, 'bottom-left')"></div>
        <div class="resize-handle resize-handle-bottom-right" @mousedown.stop="startResize($event, prompt.id, 'bottom-right')" @touchstart.stop="startResize($event, prompt.id, 'bottom-right')"></div>
      </div>
      <component
        :is="prompt.name"
        v-bind="getPromptProps(prompt)"
      />
    </div>
  </Teleport>
</template>

<script>
import Help from "./Help.vue";
import Info from "./files/Info.vue";
import Delete from "./files/Delete.vue";
import Rename from "./files/Rename.vue";
import Download from "./files/Download.vue";
import MoveCopy from "./files/MoveCopy.vue";
import NewFile from "./files/NewFile.vue";
import NewDir from "./files/NewDir.vue";
import Replace from "./files/Replace.vue";
import ReplaceRename from "./files/ReplaceRename.vue";
import Share from "./share/Share.vue";
import Upload from "./files/Upload.vue";
import CreateApi from "./users/CreateApi.vue";
import ActionApi from "./users/ActionApi.vue";
import SidebarLinks from "./sidebar/SidebarLinks.vue";
import IconPicker from "./sidebar/IconPicker.vue";
import Sidebar from "../sidebar/Sidebar.vue";
import UserEdit from "./users/UserEdit.vue";
import GroupEdit from "./users/GroupEdit.vue";
import Totp from "./users/Totp.vue";
import RequirePasswordChange from "./users/RequirePasswordChange.vue";
import Access from "./users/Access.vue";
import SourceBinding from "./users/SourceBinding.vue";
import Password from "./users/Password.vue";
import PlaybackQueue from "./viewers/PlaybackQueue.vue";
import PlaybackSpeed from "./viewers/PlaybackSpeed.vue";
import VisualizerSettings from "./viewers/VisualizerSettings.vue";
import SlideshowOptions from "./viewers/SlideshowOptions.vue";
import EditorSettings from "./viewers/EditorSettings.vue";
import SharePicker from "./share/SharePicker.vue";
import PathPicker from "./files/PathPicker.vue";
import EntityPicker from "./users/EntityPicker.vue";
import SaveBeforeExit from "./viewers/SaveBeforeExit.vue";
import CopyPasteConfirm from "./files/CopyPasteConfirm.vue";
import CloseWithActiveUploads from "./files/CloseWithActiveUploads.vue";
import Generic from "./Generic.vue";
import ShareInfo from "./share/ShareInfo.vue";
import FileList from "./files/FileListing.vue";
import Archive from "./files/Archive.vue";
import Unarchive from "./files/Unarchive.vue";
import OfficeDebug from "./admin/OfficeDebug.vue";
import ThreeJSControls from "./viewers/ThreeJSControls.vue";
import ActivityEventDetails from "./admin/ActivityEventDetails.vue";
import AnalyticsDiagnostic from "./admin/AnalyticsDiagnostic.vue";
import ConfigViewer from "./admin/ConfigViewer.vue";
import ShadowRegressions from "./admin/ShadowRegressions.vue";
import UserDefaults from "./users/UserDefaults.vue";
import ShareDefaults from "./share/ShareDefaults.vue";
import SidebarLinkDefaults from "./sidebar/SidebarLinkDefaults.vue";
import ToolAccessDefaults from "./users/ToolAccessDefaults.vue";
import UserEditTools from "./users/UserEditTools.vue";
import UserEditPreferences from "./users/UserEditPreferences.vue";
import UserEditSidebarLinks from "./users/UserEditSidebarLinks.vue";
import Quota from "./files/Quota.vue";
import NewFileTemplate from "./files/NewFileTemplate.vue";
import DefaultViewPrefs from "./viewers/DefaultViewPrefs.vue";
import MediaConversionFormats from "./viewers/MediaConversionFormats.vue";
import MediaTranscodeSettings from "./viewers/MediaTranscodeSettings.vue";
import { state, getters, mutations } from "@/store/index.ts";
import { useFullscreen } from "@/composables/preview/useFullscreen.ts";
import { getObjectProperty, omitObjectProperty, setObjectProperty } from "@/utils/browser/object.js";
import { isEditableTarget } from "@/utils/browser/editableTarget.ts";

export default {
  name: "Prompts",
  setup() {
    return { fullscreenHost: useFullscreen() };
  },
  components: {
    UserEdit,
    GroupEdit,
    Info,
    Delete,
    Rename,
    Download,
    Move: MoveCopy,
    Copy: MoveCopy,
    Share,
    NewFile,
    NewDir,
    Help,
    Replace,
    ReplaceRename,
    Totp,
    RequirePasswordChange,
    Upload,
    Sidebar,
    CreateApi,
    ActionApi,
    SidebarLinks,
    IconPicker,
    Access,
    SourceBinding,
    "source-binding": SourceBinding,
    Password,
    PlaybackQueue,
    PlaybackSpeed,
    VisualizerSettings,
    SlideshowOptions,
    EditorSettings,
    PathPicker,
    EntityPicker,
    SharePicker,
    SaveBeforeExit,
    CopyPasteConfirm,
    CloseWithActiveUploads,
    Generic,
    ShareInfo,
    FileList,
    Archive,
    Unarchive,
    OfficeDebug,
    ThreeJSControls,
    ActivityEventDetails,
    AnalyticsDiagnostic,
    ConfigViewer,
    ShadowRegressions,
    UserDefaults,
    SidebarLinkDefaults,
    ToolAccessDefaults,
    ShareDefaults,
    UserEditTools,
    UserEditPreferences,
    UserEditSidebarLinks,
    Quota,
    NewFileTemplate,
    DefaultViewPrefs,
    MediaConversionFormats,
    MediaTranscodeSettings,
  },
  data() {
    return {
      dragOffsets: {},
      dragStarts: {},
      draggingIds: new Set(),
      touchIds: {},
      sizes: {},
      resizingId: null,
      resizingEdge: null,
      resizeStart: {
        width: 0,
        height: 0,
        offsetX: 0,
        offsetY: 0,
        clientX: 0,
        clientY: 0,
      },
      /** Prompt ids that should play the border highlight (cleared after animation). */
      flashBorderIds: {},
      flashBorderTimers: {},
    };
  },
  watch: {
    prompts: {
      handler(newVal, oldVal) {
        const prev = oldVal ?? [];
        const oldIds = new Set(prev.map((p) => p.id));
        const newIds = new Set(newVal.map((p) => p.id));
        for (const p of newVal) {
          if (!oldIds.has(p.id)) {
            this.triggerPromptBorderFlash(p.id);
            this.$nextTick().then(() => this.focusPrompt(p.id));
            if (this.isEditorPrompt(p)) {
              this.ensureEditorPromptSize(p.id);
            }
          }
        }
        for (const id of oldIds) {
          if (!newIds.has(id)) {
            this.cleanupDragState(id);
          }
        }
      },
      deep: true,
    },
  },
  computed: {
    prompts() {
      // Filter out ContextMenu - it's rendered separately in Layout.vue
      const p = (state.prompts || []).filter(prompt => prompt.name !== "ContextMenu" && prompt.name !== "OverflowMenu");
      return p;
    },
    promptRightCloseButton() {
      return !!state.user?.promptRightCloseButton;
    },
    pinnedPromptExists() {
      return this.prompts.some(p => p.pinned);
    },
  },
  mounted() {
    window.addEventListener('resize', this.handleWindowResize);
    // Bubble phase so prompt inputs (e.g. Rename) handle Enter before we trigger primary action
    window.addEventListener('keydown', this.onDocumentKeydown);
  },
  beforeUnmount() {
    window.removeEventListener('resize', this.handleWindowResize);
    window.removeEventListener('keydown', this.onDocumentKeydown);
    for (const tid of Object.values(this.flashBorderTimers)) { clearTimeout(tid); }
  },
  methods: {
    triggerPromptBorderFlash(id) {
      const timer = getObjectProperty(this.flashBorderTimers, id);
      if (timer) {
        clearTimeout(timer);
      }
      this.flashBorderIds = setObjectProperty(this.flashBorderIds, id, true);
      this.flashBorderTimers = setObjectProperty(this.flashBorderTimers, id, setTimeout(() => {
        const next = omitObjectProperty(this.flashBorderIds, id);
        this.flashBorderIds = next;
        this.flashBorderTimers = omitObjectProperty(this.flashBorderTimers, id);
      }, 500));
    },
    getFocusable(root) {
      const selector = 'a[href], button, input, select, textarea, [tabindex]';
      return Array.from(root.querySelectorAll(selector)).filter(
        (el) => el.tabIndex >= 0 && !el.disabled && el.getClientRects().length > 0,
      );
    },
    focusPrompt(id) {
      const root = this.getPromptElement(id);
      if (!root || root.contains(document.activeElement)) return;
      const target = this.getFocusable(root).find((el) => !el.classList.contains('prompt-close')) || root;
      target.focus({ preventScroll: true });
    },
    trapTabFocus(event, id) {
      const root = this.getPromptElement(id);
      if (!root) return;
      const items = this.getFocusable(root);
      if (!items.length) {
        event.preventDefault();
        root.focus({ preventScroll: true });
        return;
      }
      const first = items[0];
      const last = items.at(-1);
      const active = document.activeElement;
      if (!root.contains(active) || active === root) {
        event.preventDefault();
        (event.shiftKey ? last : first).focus();
      } else if (event.shiftKey && active === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && active === last) {
        event.preventDefault();
        first.focus();
      }
    },
    handleWindowResize() {
      const maxWidth = window.innerWidth * 0.9;
      const maxHeight = window.innerHeight * 0.9;

      for (const prompt of this.prompts) {
        const size = this.sizes[prompt.id];
        if (size) {
          if (size.width > maxWidth || size.height > maxHeight) {
            this.sizes[prompt.id] = {
              width: Math.min(size.width, maxWidth),
              height: Math.min(size.height, maxHeight),
            };
          }
        }

        const el = this.getPromptElement(prompt.id);
        if (el) {
          this.clampDragOffset(prompt.id, el);
        }
      }
    },
    isTopmost(id) {
      const allPrompts = this.prompts;
      return allPrompts.at(-1)?.id === id;
    },
    isDragging(id) {
      return this.draggingIds.has(id);
    },
    isBlocked(prompt) {
      // If there is a pinned prompt and this prompt isn't it, it's blocked
      if (this.pinnedPromptExists && !prompt.pinned) return true;
      // If this prompt has any open child, also it's blocked (parent)
      if (this.prompts.some(p => p.parentId === prompt.id)) return true;
      return false;
    },
    isEditorPrompt(prompt) {
      return prompt?.name === "analytics-diagnostic" || prompt?.name === "config-viewer" || prompt?.name === "shadow-regressions" || prompt?.name === "user-defaults" || prompt?.name === "sidebar-link-defaults" || prompt?.name === "tool-access-defaults" || prompt?.name === "share-defaults" || prompt?.name === "sidebarLinks" || prompt?.name === "sidebarlinks" || prompt?.name === "user-edit-preferences" || prompt?.name === "user-edit-tools" || prompt?.name === "user-edit-sidebar-links";
    },
    ensureEditorPromptSize(id) {
      if (getObjectProperty(this.sizes, id)) {
        return;
      }
      const width = Math.min(720, Math.round(window.innerWidth * 0.9));
      const height = Math.min(Math.round(window.innerHeight * 0.65), Math.round(window.innerHeight * 0.8));
      this.sizes = setObjectProperty(this.sizes, id, { width, height });
    },
    getPromptProps(prompt) {
      const rawProps = { ...(prompt.props || {}) };
      // Title is prompt chrome only (Prompts.vue header); must not fall through as a native tooltip.
      delete rawProps.title;
      const baseProps = {
        ...rawProps,
        promptId: prompt.id,
      };
      if (prompt.name === "move" || prompt.name === "copy") {
        return {
          ...baseProps,
          operation: prompt.name,
        };
      }
      return baseProps;
    },
    makeTopPrompt(id) {
      if (getters.isMobile()) return; // Don't allow in mobile since we can lose the prompt easily.
      const prompt = this.prompts.find(p => p.id === id);
      if (!prompt) return;
      if (this.pinnedPromptExists && !prompt.pinned) return;
      const index = state.prompts.findIndex(p => p.id === id);
      if (index === -1) return;
      const pinnedCount = state.prompts.filter(p => p.pinned).length;
      const targetIndex = state.prompts.length - pinnedCount;
      if (index >= targetIndex) return;
      const [movedPrompt] = state.prompts.splice(index, 1);
      state.prompts.splice(targetIndex, 0, movedPrompt);
    },
    getDisplayTitle(promptName) {
      // convert to lowercase
      // Explicit switch statement for compile-time safety with ESLint i18n validation
      switch (promptName.toLowerCase()) {
        case "entitypicker":
          return this.$t("general.select");
        case "group-edit":
          return this.$t("access.editGroup");
        case "user-edit":
          return this.$t("settings.modifyOtherUser");
        case "delete":
          return this.$t("prompts.deleteTitle");
        case "access":
          return this.$t("access.rules");
        case "source-binding":
          return this.$t("access.addGroupToSource");
        case "quota":
          return this.$t("quotas.title");
        case "officedebug":
          return this.$t("onlyoffice.debug");
        case "download":
          return this.$t("general.downloadFiles");
        case "move":
          return this.$t("general.move");

        case "copy":
          return this.$t("general.copy");
        case "rename":
          return this.$t("general.rename");
        case "share":
          return this.$t("general.share");
        case "replace":
          return this.$t("general.replace");
        case "info":
          return this.$t("prompts.fileInfo");
        case "help":
          return this.$t("general.help");
        case "analytics-diagnostic":
          return this.$t("settings.analyticsView");
        case "config-viewer":
          return this.$t("settings.configViewer");
        case "shadow-regressions":
          return this.$t("media.shadowRegressionsView");
        case "user-defaults":
          return this.$t("settings.userDefaults");
        case "sidebar-link-defaults":
          return this.$t("sidebar.sidebarLinkDefaults");
        case "tool-access-defaults":
          return this.$t("tools.toolAccessDefaults");
        case "share-defaults":
          return this.$t("share.shareDefaults");
        case "user-edit-preferences":
          return this.$t("settings.userEditPreferences");
        case "user-edit-tools":
          return this.$t("settings.userEditTools");
        case "user-edit-sidebar-links":
          return this.$t("settings.userEditSidebarLinks");
        case "upload":
          return this.$t("general.upload");
        case "createapi":
          return this.$t("api.createTitle");
        case "actionapi":
          return this.$t("api.title");
        case "sidebarlinks":
          return this.$t("sidebar.customizeLinks");
        case "password":
          return this.$t("general.password");
        case "playbackqueue":
          return this.$t("player.QueuePlayback");
        case "playbackspeed":
          return this.$t("player.playbackSpeed.title");
        case "visualizersettings":
          return this.$t("player.visualizer.settings");
        case "slideshowoptions":
          return this.$t("slideshow.title");
        case "editorsettings":
          return this.$t("editor.settings.title");
        case "pathpicker":
          return this.$t("prompts.selectPath");
        case "savebeforeexit":
          return this.$t("prompts.saveBeforeExit");
        case "copypasteconfirm":
          return this.$t("prompts.copyPasteConfirm");
        case "closewithactiveuploads":
          return this.$t("prompts.closeWithActiveUploads");
        case "shareinfo":
          return this.$t("share.shareInfo");
        case "totp":
          return this.$t("otp.name");
        case "requirepasswordchange":
          return this.$t("login.requirePasswordChangeTitle");
        case "useredit":
          return this.$t("settings.modifyOtherUser");
        case "deleteuser":
          return this.$t("prompts.deleteUserMessage");
        case "iconpicker":
          return this.$t("sidebar.pickIcon");
        case "newfile":
          return this.$t("prompts.newFile");
        case "newdir":
          return this.$t("general.newFolder");
        case "replace-rename":
          return this.$t("general.replace");
        case "archive":
          return this.$t("prompts.archive");
        case "unarchive":
          return this.$t("prompts.unarchive");
        case "threejscontrols":
          return this.$t("threejs.controls");
        case "activityeventdetails":
          return this.$t("general.details");
        case "new-file-template":
          return this.$t("prompts.newFileTemplate")
        case "default-view-prefs":
          return this.$t("profileSettings.defaultViewMode");
        default:
          console.error("[Prompts.vue] unknown prompt name", promptName);
          // Fallback for unknown prompt types
          return promptName;
      }
    },
    closeTopPrompt(id) {
      mutations.closeTopPrompt(id);
    },
    cleanupDragState(id) {
      this.dragOffsets = omitObjectProperty(this.dragOffsets, id);
      this.dragStarts = omitObjectProperty(this.dragStarts, id);
      this.touchIds = omitObjectProperty(this.touchIds, id);
      this.draggingIds.delete(id);
      this.sizes = omitObjectProperty(this.sizes, id);
    },
    /**
     * Escape closes the top prompt. Enter clicks the last `.card-actions` button (far right in DOM).
     * If that button is disabled, Enter does nothing. Skips when focus is in a text field / contenteditable.
     */
    onDocumentKeydown(event) {
      if (this.prompts.length === 0) {
        return;
      }
      // get last prompt by id
      const top = getters.currentPrompt();
      if (this.isBlocked(top)) {
        return;
      }
      if (event.key === 'Tab') {
        this.trapTabFocus(event, top.id);
        return;
      }
      if (event.key === 'Escape') {
        event.preventDefault();
        event.stopImmediatePropagation();
        this.closeTopPrompt(top.id);
        return;
      }

      if (event.key !== 'Enter' || event.repeat) {
        return;
      }
      if (event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) {
        return;
      }
      if (event.defaultPrevented) {
        return;
      }
      const active = document.activeElement;
      if (active?.tagName === 'BUTTON' && this.getPromptElement(top.id)?.contains(active)) {
        return;
      }
      // Prompts with their own Enter handling on the input (e.g. NewDir/NewFile
      // submit on keyup) would otherwise submit twice: once from this click
      // on keydown, once from the input's keyup. Let the input handle Enter.
      if (isEditableTarget(event.target)) {
        return;
      }

      const primary = this.findPrimaryActionButton(top.id);
      if (!primary) {
        return;
      }
      event.preventDefault();
      event.stopPropagation();
      primary.click();
    },
    findPrimaryActionButton(promptId) {
      const root = this.getPromptElement(promptId);
      if (!root) {
        return null;
      }
      const buttons = Array.from(root.querySelectorAll('.card-actions button'));
      if (!buttons.length) {
        return null;
      }
      const last = buttons.at(-1);
      if (last.disabled) {
        return null;
      }
      return last;
    },
    getPointerPos(e, type) {
      if (type === "touch") {
        const t = e.touches?.[0];
        return t ? { x: t.clientX, y: t.clientY } : null;
      }
      return { x: e.clientX, y: e.clientY };
    },
    clampDragOffset(id, el) {
      if (!el || typeof el.getBoundingClientRect !== "function") return;

      const viewportW = window.innerWidth;
      const viewportH = window.innerHeight;
      const headerEl = el.querySelector?.(".prompt-taskbar");
      const headerHeight = headerEl ? headerEl.getBoundingClientRect().height : 40;
      const rect = el.getBoundingClientRect();
      const windowHeight = rect.height;
      const offset = getObjectProperty(this.dragOffsets, id) || { x: 0, y: 0 };
      const centerX = viewportW / 2 + offset.x;
      const centerY = viewportH / 2 + offset.y;

      const minCenterX = 0;
      const maxCenterX = viewportW;
      const minCenterY = windowHeight / 2;
      const maxCenterY = viewportH - headerHeight / 2;
      const clampedX = Math.max(minCenterX, Math.min(maxCenterX, centerX));
      const clampedY = Math.max(minCenterY, Math.min(maxCenterY, centerY));

      this.dragOffsets = setObjectProperty(this.dragOffsets, id, {
        x: clampedX - viewportW / 2,
        y: clampedY - viewportH / 2,
      });
    },
    getPromptElement(id) {
      const windows = this.$refs.promptWindow;
      const prompt = this.prompts.find(p => p.id === id);
      if (!prompt) return null;
      return Array.isArray(windows)
        ? windows.find(w => w?.dataset.promptId === String(id))
        : windows;
    },
    onPointerDown(e, id, type) {
      this.makeTopPrompt(id);
      if (type === "mouse" && e.button !== 0) return;
      if (type === "touch") {
        const touchId = e.changedTouches?.[0]?.identifier;
        if (touchId !== undefined) {
          this.touchIds = setObjectProperty(this.touchIds, id, touchId);
        }
      }

      const pos = this.getPointerPos(e, type);
      if (!pos) return;

      let dragOffsets = this.dragOffsets;
      const existingOffset = getObjectProperty(dragOffsets, id);
      if (!existingOffset) {
        dragOffsets = setObjectProperty(dragOffsets, id, { x: 0, y: 0 });
        this.dragOffsets = dragOffsets;
      }
      const offset = getObjectProperty(this.dragOffsets, id);
      this.dragStarts = setObjectProperty(this.dragStarts, id, {
        x: pos.x - offset.x,
        y: pos.y - offset.y,
      });
      this.draggingIds.add(id);

      const move = (moveEvent) => this.onPointerMove(moveEvent, id, type);
      const end = (endEvent) => this.onPointerEnd(endEvent, id, type, move, end);

      if (type === "mouse") {
        window.addEventListener("mousemove", move);
        window.addEventListener("mouseup", end);
      } else {
        window.addEventListener("touchmove", move, { passive: false });
        window.addEventListener("touchend", end, { passive: true });
        window.addEventListener("touchcancel", end, { passive: true });
      }
    },
    onPointerMove(e, id, type) {
      const dragStart = getObjectProperty(this.dragStarts, id);
      if (!dragStart) return;
      let pos;
      if (type === "touch") {
        if (!e.touches) return;
        const t = Array.from(e.touches).find((touch) => touch.identifier === getObjectProperty(this.touchIds, id));
        if (!t) return;
        e.preventDefault();
        pos = { x: t.clientX, y: t.clientY };
      } else {
        pos = { x: e.clientX, y: e.clientY };
      }

      this.dragOffsets = setObjectProperty(this.dragOffsets, id, {
        x: pos.x - dragStart.x,
        y: pos.y - dragStart.y,
      });

      // Find the element for this prompt
      const el = this.getPromptElement(id);
      if (el) this.clampDragOffset(id, el);
    },
    onPointerEnd(_e, id, type, moveHandler, endHandler) {
      if (type === "touch") {
        this.touchIds = omitObjectProperty(this.touchIds, id);
        window.removeEventListener("touchmove", moveHandler);
        window.removeEventListener("touchend", endHandler);
        window.removeEventListener("touchcancel", endHandler);
      } else {
        window.removeEventListener("mousemove", moveHandler);
        window.removeEventListener("mouseup", endHandler);
      }
      this.dragStarts = omitObjectProperty(this.dragStarts, id);
      this.draggingIds.delete(id);
    },
    startResize(e, id, edge) {
      const type = e.type === 'touchstart' ? 'touch' : 'mouse';
      const pos = this.getPointerPos(e, type);
      if (!pos) return;
      // Find the window
      const el = this.getPromptElement(id);
      if (!el) return;
      // Capture current size (if not already fixed, set it)
      let sizes = this.sizes;
      const existingSize = getObjectProperty(sizes, id);
      if (!existingSize) {
        sizes = setObjectProperty(sizes, id, {
          width: el.offsetWidth,
          height: el.offsetHeight,
        });
        this.sizes = sizes;
      }
      const currentSize = getObjectProperty(this.sizes, id);
      const dragOffset = getObjectProperty(this.dragOffsets, id) || { x: 0, y: 0 };
      // Initial values
      this.resizingId = id;
      this.resizingEdge = edge;
      this.resizeStart = {
        width: currentSize.width,
        height: currentSize.height,
        offsetX: dragOffset.x,
        offsetY: dragOffset.y,
        clientX: pos.x,
        clientY: pos.y,
      };

      const moveHandler = (moveEvent) => this.onResizeMove(moveEvent, type);
      const endHandler = (endEvent) => this.onResizeEnd(endEvent, type, moveHandler, endHandler);

      if (type === 'mouse') {
        window.addEventListener('mousemove', moveHandler);
        window.addEventListener('mouseup', endHandler);
      } else {
        window.addEventListener('touchmove', moveHandler, { passive: false });
        window.addEventListener('touchend', endHandler, { passive: true });
        window.addEventListener('touchcancel', endHandler, { passive: true });
      }
      e.preventDefault();
      e.stopPropagation();
    },
    onResizeMove(e, type) {
      if (!this.resizingId) return;
      const pos = this.getPointerPos(e, type);
      if (!pos) return;
      if (type === 'touch') {
        e.preventDefault(); // prevent scrolling while resizing
      }

      const id = this.resizingId;
      const edge = this.resizingEdge;
      const start = this.resizeStart;

      const dx = pos.x - start.clientX;
      const dy = pos.y - start.clientY;

      let newWidth = start.width;
      let newHeight = start.height;
      let deltaOffsetX = 0;
      let deltaOffsetY = 0;

      const MIN_WIDTH = 200;
      const MIN_HEIGHT = 150;

      // Calculate new dimensions and the required offset change to keep opposite edges fixed
      // If not we'll have some weird behaviors when resizing.
      if (edge.includes('left')) {
        newWidth = Math.max(MIN_WIDTH, start.width - dx);
        deltaOffsetX = -(newWidth - start.width) / 2;   // right
      } else if (edge.includes('right')) {
        newWidth = Math.max(MIN_WIDTH, start.width + dx);
        deltaOffsetX = +(newWidth - start.width) / 2;   // left
      }
      if (edge.includes('top') && !edge.includes('left') && !edge.includes('right')) {
        // pure top edge, not part of a corner
        newHeight = Math.max(MIN_HEIGHT, start.height - dy);
        deltaOffsetY = -(newHeight - start.height) / 2; // bottom
      } else if (edge.includes('bottom') && !edge.includes('left') && !edge.includes('right')) {
        // pure bottom edge
        newHeight = Math.max(MIN_HEIGHT, start.height + dy);
        deltaOffsetY = +(newHeight - start.height) / 2; // top
      } else if (edge.includes('top-left')) {
        newWidth = Math.max(MIN_WIDTH, start.width - dx);
        newHeight = Math.max(MIN_HEIGHT, start.height - dy);
        deltaOffsetX = -(newWidth - start.width) / 2;
        deltaOffsetY = -(newHeight - start.height) / 2;
      } else if (edge.includes('top-right')) {
        newWidth = Math.max(MIN_WIDTH, start.width + dx);
        newHeight = Math.max(MIN_HEIGHT, start.height - dy);
        deltaOffsetX = +(newWidth - start.width) / 2;
        deltaOffsetY = -(newHeight - start.height) / 2;
      } else if (edge.includes('bottom-left')) {
        newWidth = Math.max(MIN_WIDTH, start.width - dx);
        newHeight = Math.max(MIN_HEIGHT, start.height + dy);
        deltaOffsetX = -(newWidth - start.width) / 2;
        deltaOffsetY = +(newHeight - start.height) / 2;
      } else if (edge.includes('bottom-right')) {
        newWidth = Math.max(MIN_WIDTH, start.width + dx);
        newHeight = Math.max(MIN_HEIGHT, start.height + dy);
        deltaOffsetX = +(newWidth - start.width) / 2;
        deltaOffsetY = +(newHeight - start.height) / 2;
      }
      // Update sizes
      this.sizes = setObjectProperty(this.sizes, id, { width: newWidth, height: newHeight });
      // Update drag
      this.dragOffsets = setObjectProperty(this.dragOffsets, id, {
        x: start.offsetX + deltaOffsetX,
        y: start.offsetY + deltaOffsetY,
      });
      // Clamp to viewport
      const el = this.getPromptElement(id);
      if (el) this.clampDragOffset(id, el);
    },
    onResizeEnd(_e, type, moveHandler, endHandler) {
      if (type === 'mouse') {
        window.removeEventListener('mousemove', moveHandler);
        window.removeEventListener('mouseup', endHandler);
      } else {
        window.removeEventListener('touchmove', moveHandler);
        window.removeEventListener('touchend', endHandler);
        window.removeEventListener('touchcancel', endHandler);
      }
      this.resizingId = null;
      this.resizingEdge = null;
      this.resizeStart = { width:0, height:0, offsetX:0, offsetY:0, clientX:0, clientY:0 };
    },
  },
};
</script>

<style scoped>
/* Floating window base styles */
.floating-window {
  border-radius: var(--borderRadius);
  position: fixed;
  top: 50%;
  left: 50%;
  transform: translate(-50%, -50%);
  z-index: 6;
  max-width: 40em;
  width: 90%;
  max-height: 80vh;
  animation: .1s show forwards;
  display: flex !important;
  flex-direction: column;
  overflow: clip;
  color: var(--textPrimary);
  text-align: start;
}

@keyframes show {
  from {
    opacity: 0;
  }
  to {
    opacity: 1;
  }
}

@keyframes prompt-border-flash {
  from {
    border-color: color-mix(in srgb, var(--primaryColor) 45%, var(--surfaceSecondary));
  }
  to {
    border-color: var(--surfaceSecondary);
  }
}

.floating-window.prompt-open-flash {
  animation: show 0.20s forwards, prompt-border-flash 0.60s ease-out forwards;
}

.floating-window > :deep(.card-content) {
  position: relative;
  z-index: 1;
  padding: 0.5em;
  padding-top: 3.5em;
  padding-bottom: 3.5em;
  margin-top: 1px;
  margin-bottom: 1px;
  flex: 1 1 auto;
  overflow: auto;
  min-height: 0;
  overscroll-behavior: contain;
}

.floating-window > :deep(.card-content.no-buttons) {
  padding-bottom: 0.5em;
}

.floating-window > :deep(.card-content.prompt-panel) {
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.floating-window.editor-prompt:not([style*="height"]) {
  height: min(65vh, 80vh);
  min-height: 320px;
}

.floating-window > :deep(.card-actions) {
  position: absolute;
  z-index: 10;
  bottom: 0;
  left: 0;
  right: 0;
  display: flex;
  justify-content: flex-end;
  padding: 0.5em;
  height: 3em;
  gap: 0.25em;
}

.floating-window :deep(.prompt-taskbar) {
  background-color: var(--panel-bg);
  backdrop-filter: var(--panel-blur);
}

.floating-window :deep(.card-actions) {
  backdrop-filter: blur(12px);
  background-color: transparent;
}

.floating-window.is-dragging {
  border-color: var(--primaryColor);
  user-select: none;
}

.floating-window.is-dragging > :deep(.card-content),
.floating-window.is-dragging > :deep(.card-actions) {
  pointer-events: none;
}

.floating-window.is-resizing {
  border-color: var(--primaryColor);
}

/* Block all interactions but allow move and resize */
.floating-window.blocked > :not(.prompt-taskbar, .resize-handles) {
  pointer-events: none;
}

.floating-window.blocked {
  cursor: not-allowed;
  user-select: none;
  opacity: 0.7;
  filter: brightness(0.90);
  transition: opacity 0.5s, filter 0.5s;
}

.prompt-close {
  position: relative;
  z-index: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 2em;
  height: 2em;
  padding: 0;
  border: none;
  border-radius: 50%;
  background: #c62828;
  color: #fff;
  cursor: pointer;
  transition: background 0.15s, filter 0.15s;
}

.prompt-close:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

.prompt-behind {
  filter: brightness(0.85);
  transition: filter 0.5s;
}

.prompt-taskbar {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  display: flex;
  align-items: center;
  cursor: grab;
  user-select: none;
  touch-action: none;
  transition: background 0.15s;
  background: var(--surfaceSecondary);
  height: 3em;
  z-index: 10;
}

.prompt-taskbar:hover {
  background: color-mix(in srgb, var(--primaryColor) 12%, var(--surfaceSecondary, #f5f5f5));
}

.prompt-taskbar.is-dragging {
  cursor: grabbing;
  background: color-mix(in srgb, var(--primaryColor) 18%, var(--surfaceSecondary, #f5f5f5));
}

.prompt-close-right .prompt-close {
  order: 3;
}

.prompt-resize-corner {
  position: relative;
  z-index: 1;
  cursor: ne-resize;
  transition: opacity 0.2s ease;
  opacity: 0.5;
  flex-shrink: 0;
  margin-left: auto;
}

.prompt-close-right .prompt-resize-corner {
  order: -1;
  margin-left: 0;
  margin-right: auto;
}

.prompt-close:hover {
  background: #b71c1c;
  filter: brightness(1.1);
}

.prompt-close .material-symbols {
  font-size: 1em;
}

.prompt-resize-corner-left {
  cursor: nw-resize;
}

.prompt-resize-corner:hover {
  opacity: 1;
}

.prompt-taskbar-drag {
  position: absolute;
  inset: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  pointer-events: none;
}

.prompt-title {
  font-weight: 500;
  font-size: 1rem;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 80%;
  color: var(--textPrimary);
}

.resize-handles {
  position: absolute;
  inset: 0;
  pointer-events: none;
}

.resize-handle {
  position: absolute;
  pointer-events: auto;
  background: transparent;
  z-index: 20;
}

.resize-handle-top {
  top: -5px;
  left: 5px;
  right: 5px;
  height: 10px;
  cursor: n-resize;
}

.resize-handle-bottom {
  bottom: -5px;
  left: 5px;
  right: 5px;
  height: 10px;
  cursor: s-resize;
}

.resize-handle-left {
  left: -5px;
  top: 5px;
  bottom: 5px;
  width: 10px;
  cursor: w-resize;
}

.resize-handle-right {
  right: -5px;
  top: 5px;
  bottom: 5px;
  width: 10px;
  cursor: e-resize;
}

.resize-handle-top-left {
  top: -5px;
  left: -5px;
  width: 15px;
  height: 15px;
  cursor: nw-resize;
}

.resize-handle-top-right {
  top: -5px;
  right: -5px;
  width: 15px;
  height: 15px;
  cursor: ne-resize;
}

.resize-handle-bottom-left {
  bottom: -5px;
  left: -5px;
  width: 15px;
  height: 15px;
  cursor: sw-resize;
}

.resize-handle-bottom-right {
  bottom: -5px;
  right: -5px;
  width: 15px;
  height: 15px;
  cursor: se-resize;
}

</style>
