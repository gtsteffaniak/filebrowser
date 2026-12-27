<template>
  <component
    :is="isClickable ? 'a' : 'div'"
    :href="isClickable ? getUrl() : undefined"
    class="listing-item clickable no-select"
    :class="{
      activebutton: isSelected,
      'pinned-item': isPinned,
      hiddenFile: isHiddenNotSelected && !isDraggedOver,
      'half-selected': isDraggedOver,
      'drag-hover': isDraggedOver,
    }"
    :id="getID"
    role="button"
    tabindex="0"
    :draggable="isClickable ? isDraggable : undefined"
    @dragstart="clickable && dragStart($event)"
    @dragleave="clickable && dragLeave($event)"
    @dragover="clickable && dragOver($event)"
    @drop="clickable && drop($event)"
    :data-dir="isDir"
    :data-type="type"
    :data-name="name"
    :data-index="index"
    :aria-label="name"
    :aria-selected="isSelected"
    @contextmenu="onRightClick"
    @click="click"
    @touchstart.passive="addSelected"
    @touchmove.passive="handleTouchMove"
    @touchend.passive="cancelContext"
    @mouseup="cancelContext"
  >
    <div :class="{ 'gallery-div': galleryView }">
      <Icon
        :mimetype="type"
        :active="isClickable ? isSelected : undefined"
        :thumbnailUrl="isThumbnailInView ? thumbnailUrl : ''"
        :filename="name"
        :hasPreview="hasPreview"
        :modified="modified"
        :created="isClickable ? undefined : created"
        :path="path"
        :source="source"
        :size="size"
        :isShared="isShared"
        :viewToken="viewToken"
        :textPreviewUrl="textPreviewUrl"
      />
      <button
        v-if="quickDownloadEnabled && galleryView"
        type="button"
        class="material-symbols overlay-icon overlay-icon--bottom clickable"
        aria-label="Download"
        @keydown.enter.stop="$event.repeat && $event.preventDefault()"
        @keydown.space.stop
        @click.stop.prevent="downloadFile"
      >file_download</button>
    </div>

    <div class="text">
      <!-- For list/compact pin inside .name (inline), or if inlinePin is true (like on FileList) -->
      <p v-if="isListMode || inlinePin" class="name">
        <span :title="nameTitle">{{ displayName }}</span>
        <i v-if="isPinned" class="material-symbols pinned-indicator">push_pin</i>
      </p>
      <!-- For other views pin is separate -->
      <p v-else class="name">
        <span :title="nameTitle">{{ displayName }}</span>
      </p>
      <p class="size" :data-order="humanSize">{{ humanSize }}</p>
      <p class="modified" @mouseenter="setModifiedTitle"><time :datetime="modified">{{ formattedTime }}</time></p>
      <p v-if="showKindColumn" class="kind">{{ kindLabel }}</p>
      <p v-if="showCreatedColumn" class="created" @mouseenter="setCreatedTitle">{{ formattedCreatedTime }}</p>
      <p v-if="hasDuration" class="duration">{{ formattedDuration }}</p>
    </div>
    <div v-if="isPinned && !isListMode && !inlinePin" class="pin-icon-wrapper">
      <i class="material-symbols pinned-indicator">push_pin</i>
    </div>

    <Icon
      @click.stop="downloadFile"
      @keydown.enter.stop.prevent="!$event.repeat && downloadFile($event)"
      @keydown.space.stop.prevent
      @keyup.space="downloadFile"
      v-if="isClickable && quickDownloadEnabled && !galleryView"
      :filename="name"
      :hasPreview="hasPreview"
      mimetype="file_download"
      class="download-icon"
      role="button"
      aria-label="Download"
      tabindex="0"
      :clickable="true"
      :isShared="isShared"
    />
  </component>
</template>

<script>
import { computed, provide, shallowRef } from "vue";
import { globalVars } from "@/utils/constants.ts";
import downloadFiles from "@/utils/download.js";
import { getHumanReadableFilesize } from "@/utils/filesizes.js";
import { getKindKey } from "@/utils/mimetype.js";
import { isTextPreviewableType } from "@/utils/textPreview.ts";
import { hasCachedThumbnailBlob } from "@/utils/cache/imageCache.ts";
import { formatDuration } from "@/utils/files.js";
import { getObjectProperty } from '@/utils/object.js';
import { resourcesApi } from "@/api/index.js";
import { checkConflict } from "@/utils/upload.ts";
import { state, getters, mutations } from "@/store/index.ts"; // Import your custom store
import { url } from "@/utils/index.ts";
import { formatTimestamp, fromNow } from "@/utils/moment.ts";
import { notify } from "@/notify/index.ts";
import { goToItemNotificationButton } from "@/utils/notificationActions.js";
import { notifyMoveCopyFailure } from "@/utils/appNotifications.js";
import Icon from "@/components/files/Icon.vue";

const selectedIndexSet = computed(() => {
  const set = new Set();
  for (const entry of state.selected) {
    if (typeof entry === "number") {
      set.add(entry);
    } else if (entry?.heldSelected) {
      for (const index of entry.heldSelected) set.add(index);
    }
  }
  return set;
});

const viewModeValue = computed(() => getters.viewMode());
const isListModeValue = computed(() => viewModeValue.value === "list" || viewModeValue.value === "compact");
const quickDownloadValue = computed(() =>
  getters.isShare() ? state.shareInfo?.quickDownload : state.user?.quickDownload
);
const showTypeColumnValue = computed(() => isListModeValue.value && state.user?.showTypeColumn);
const showCreationDateColumnValue = computed(() => isListModeValue.value && state.user?.showCreationDateColumn);

/**
 * True when this item's thumbnail was loaded before and is still cached, so the Icon can show it on
 * its first render instead of flashing the type icon until the IntersectionObserver reports the item.
 * Mirrors the source/modified/size the Icon uses for its cache lookups.
 */
function hasCachedThumbnail(item) {
  if (!item.hasPreview || !item.path || !globalVars.enableThumbs) {
    return false;
  }
  const source = getters.isShare() ? state.shareInfo?.hash : (item.source || state.req?.source);
  const modified = item.modified || state.req?.modified || "";
  const size = viewModeValue.value === "gallery" ? "large" : "small";
  return hasCachedThumbnailBlob(source, item.path, modified, size);
}

// One IntersectionObserver per scroll container for all its items.
// rootMargin only grows a real root, with root: null it does not reach past an inner scroller (#main),
// so the 500px lookahead needs the scrolling ancestor as root.
const viewportCallbacks = new WeakMap();
const viewportObservers = new WeakMap(); // root element (or WINDOW_ROOT) -> observer
const WINDOW_ROOT = {};
const scrollRootByParent = new WeakMap(); // items of one group share the same parent, look it up once

function findScrollRoot(el) {
  const parent = el.parentElement;
  if (!parent) {
    return null;
  }
  if (scrollRootByParent.has(parent)) {
    return scrollRootByParent.get(parent);
  }
  let root = null;
  for (let node = parent; node; node = node.parentElement) {
    const overflowY = getComputedStyle(node).overflowY;
    if (overflowY === "auto" || overflowY === "scroll" || overflowY === "overlay") {
      root = node;
      break;
    }
  }
  scrollRootByParent.set(parent, root);
  return root;
}

function getViewportObserver(root) {
  const key = root || WINDOW_ROOT;
  let observer = viewportObservers.get(key);
  if (!observer) {
    observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          viewportCallbacks.get(entry.target)?.(entry.isIntersecting);
        }
      },
      { root, rootMargin: "500px", threshold: 0 },
    );
    viewportObservers.set(key, observer);
  }
  return observer;
}

export default {
  name: "item",
  components: {
    Icon,
  },
  data() {
    return {
      isThumbnailInView: hasCachedThumbnail(this),
      isDraggedOver: false,
      localSelected: false,
    };
  },
  emits: {
    "item-select": (payload) => payload != null && "index" in payload,
    "select-range": (payload) => payload != null && "startIndex" in payload && "endIndex" in payload,
  },
  setup() {
    // The Icons inside this item inject it with Icon.vue
    // we're using setup for now temporarily as is more easy than convert the whole component to script setup.
    const viewportRef = shallowRef(false);
    provide("inView", viewportRef);
    return {
      setInView(visible) {
        viewportRef.value = visible;
      },
      touches: 0,
      touchStartX: 0,
      touchStartY: 0,
      isLongPress: false,
      isSwipe: false,
      contextTimeout: null,
      observedEl: null,
      observer: null,
      isUnmounted: false,
    };
  },
  props: {
    name: String,
    isDir: Boolean,
    source: String,
    type: String,
    size: Number,
    modified: String,
    created: String,
    index: [Number, String],
    readOnly: Boolean,
    path: String,
    reducedOpacity: Boolean,
    hash: String,
    hasPreview: Boolean,
    metadata: Object,
    hasDuration: Boolean,
    isShared: {
      type: Boolean,
      default: false,
    },
    displayFullPath: Boolean,
    updateGlobalState: {
      type: Boolean,
      default: true,
    },
    isSelectedProp: {
      type: Boolean,
      default: null, // null means use internal state
    },
    clickable: {
      type: Boolean,
      default: true,
    },
    forceFilesApi: {
      type: Boolean,
      default: false,
    },
    showLimitedOptions: {
      type: Boolean,
      default: false,
    },
    disableContextMenu: {
      type: Boolean,
      default: false,
    },
    inlinePin: {
      type: Boolean,
      default: false,
    },
    pinned: {
      type: Boolean,
      default: false,
    },
    viewToken: {
      type: String,
      default: "",
    },
  },
  computed: {
    displayName() {
      // If displayFullPath is true, show the full path, otherwise just the name
      return this.displayFullPath ? this.path : this.name;
    },
    nameTitle() {
      return this.displayName;
    },
    modifiedTitle() {
      return state.user?.dateFormat
        ? fromNow(this.modified, state.user?.locale)
        : formatTimestamp(this.modified, state.user?.locale, { seconds: false });
    },
    createdTitle() {
      if (!this.created) return "";
      return state.user?.dateFormat
        ? fromNow(this.created, state.user?.locale)
        : formatTimestamp(this.created, state.user?.locale, { seconds: false });
    },
    galleryView() {
      return viewModeValue.value === "gallery";
    },
    quickDownloadEnabled() {
      return quickDownloadValue.value;
    },
    isHiddenNotSelected() {
      return !this.isSelected && this.reducedOpacity;
    },
    getID() {
      return url.base64Encode(encodeURIComponent(`${this.source}::${this.path}`));
    },
    quickNav() {
      return state.user.singleClick && !state.multiple;
    },
    selected() {
      return state.selected;
    },
    isSelected() {
      if (!this.updateGlobalState) {
        // If parent provides isSelectedProp, use it; otherwise use local state
        return this.isSelectedProp !== null ? this.isSelectedProp : this.localSelected;
      }
      return selectedIndexSet.value.has(Number(this.index));
    },
    isDraggable() {
      return (
        (this.readOnly === undefined && getters.sourcePermissions(this.source).modify)
        || state.shareInfo.allowCreate
      );
    },
    canDrop() {
      if (!this.isDir) return false;
      if (this.readOnly === true) return false;

      for (const i of this.selected) {
        const item = getObjectProperty(state.req.items, i);
        if (!item) continue;
        // Also check if we're trying to drop an item onto itself
        if (item.path === this.path && state.req.source === this.source) {
          return false;
        }
        if (item.index === this.index) {
          return false;
        }
      }
      return true;
    },
    thumbnailUrl() {
      if (!globalVars.enableThumbs) {
        return "";
      }

      // Use the path prop if available (e.g., in duplicate finder),
      // otherwise construct from state.req.path + name (normal file listing)
      let previewPath;
      if (this.path) {
        previewPath = this.path;
      } else if (state.req?.path && this.name) {
        previewPath = url.joinPath(state.req.path, this.name);
      } else {
        return "";
      }

      // If forceFilesApi is true, always use authenticated files API
      if (this.forceFilesApi) {
        return resourcesApi.getPreviewURL(this.source || state.req?.source, previewPath, this.modified);
      }

      if (getters.isShare()) {
        return resourcesApi.getPreviewURLPublic(previewPath);
      }
      return resourcesApi.getPreviewURL(this.source || state.req?.source, previewPath, this.modified);
    },
    textPreviewUrl() {
      // The text preview endpoint is JSON, not an image, so it needs its own URL.
      // Reuse the same path resolution as thumbnailUrl so duplicates/FileTree work.
      if (!globalVars.enableThumbs) {
        return "";
      }
      // Only text-previewable names have a preview; other items must never build a URL
      // (a DuplicateFinder row can pass a text-like name with no source).
      if (!isTextPreviewableType(this.type)) {
        return "";
      }
      let previewPath;
      if (this.path) {
        previewPath = this.path;
      } else if (state.req?.path && this.name) {
        previewPath = url.joinPath(state.req.path, this.name);
      } else {
        return "";
      }
      // getTextPreviewURL throws without a source; return "" so the icon falls back.
      const source = this.source || state.req?.source;
      if (this.forceFilesApi) {
        return source ? resourcesApi.getTextPreviewURL(source, previewPath) : "";
      }
      if (getters.isShare()) {
        return resourcesApi.getTextPreviewURLPublic(previewPath);
      }
      return source ? resourcesApi.getTextPreviewURL(source, previewPath) : "";
    },
    isClickable() {
      return this.clickable;
    },
    isPinned() {
      return this.pinned;
    },
    // Computed properties for display values - Vue caches these automatically!
    humanSize() {
      return this.type === "invalid_link"
        ? "invalid link"
        : getHumanReadableFilesize(this.size);
    },
    formattedTime() {
      return getters.getTime(this.modified);
    },
    formattedCreatedTime() {
      if (!this.created) return "";
      return getters.getTime(this.created);
    },
    kindLabel() {
      switch (getKindKey(this.type)) {
        case "directory":
          return this.$t("general.folder");
        case "archive":
          return this.$t("fileTypes.archive");
        case "audio":
          return this.$t("fileTypes.audio");
        case "document":
          return this.$t("fileTypes.document");
        case "ebook":
          return this.$t("fileTypes.ebook");
        case "font":
          return this.$t("fileTypes.font");
        case "image":
          return this.$t("fileTypes.image");
        case "text":
          return this.$t("fileTypes.text");
        case "video":
          return this.$t("fileTypes.video");
        case "3d-model":
          return this.$t("fileTypes.model3d");
        case "invalid_link":
          return this.$t("fileTypes.brokenLink");
        default:
          return this.$t("fileTypes.other");
      }
    },
    formattedDuration() {
      return formatDuration(this.metadata?.duration);
    },
    showKindColumn() {
      return !this.showLimitedOptions && showTypeColumnValue.value;
    },
    showCreatedColumn() {
      return !this.showLimitedOptions && showCreationDateColumnValue.value;
    },
    isListMode() {
      return isListModeValue.value;
    },
  },
  async mounted() {
    await this.observeViewport();
  },
  watch: {
    hasPreview(value) {
      if (value && !this.observedEl) {
        void this.observeViewport();
      }
    },
  },
  beforeUnmount() {
    this.isUnmounted = true;
    if (this.observedEl) {
      this.observer?.unobserve(this.observedEl);
      this.observer = null;
      viewportCallbacks.delete(this.observedEl);
      this.observedEl = null;
    }
  },
  methods: {
    async observeViewport() {
      if (!this.hasPreview && getKindKey(this.type) !== "3d-model") return;
      await this.$nextTick();
      if (this.isUnmounted || this.observedEl) return;
      if (this.$el && this.$el instanceof Element) {
        this.observedEl = this.$el;
        viewportCallbacks.set(this.$el, (visible) => {
          this.setInView(visible);
          if (visible) {
            this.isThumbnailInView = true;
          }
        });
        this.observer = getViewportObserver(findScrollRoot(this.$el));
        this.observer.observe(this.$el);
      }
    },
    setModifiedTitle(event) {
      event.currentTarget.title = this.modifiedTitle;
    },
    setCreatedTitle(event) {
      event.currentTarget.title = this.createdTitle;
    },
    /** @param {MouseEvent | KeyboardEvent} event */
    downloadFile(event) {
      event.preventDefault();
      event.stopPropagation();
      if (this.updateGlobalState) {
        mutations.resetSelected();
        mutations.addSelected(this.index);
        downloadFiles(state.selected);
      } else {
        // Emit selection event for local handling
        this.$emit('item-select', { index: this.index, selected: true });
      }
    },
    /** @param {TouchEvent} event */
    handleTouchMove(event) {
      if (!state.isSafari) return;
      const touch = event.touches[0];
      const deltaX = Math.abs(touch.clientX - this.touchStartX);
      const deltaY = Math.abs(touch.clientY - this.touchStartY);
      // Set a threshold for movement to detect a swipe
      const movementThreshold = 10; // Adjust as needed
      if (deltaX > movementThreshold || deltaY > movementThreshold) {
        this.isSwipe = true;
        this.cancelContext(); // Cancel long press if swipe is detected
      }
    },
    handleTouchEnd() {
      if (!state.isSafari) return;
      this.cancelContext(); // Clear timeout
      this.isSwipe = false; // Reset swipe state
    },
    cancelContext() {
      if (this.contextTimeout) {
        clearTimeout(this.contextTimeout);
        this.contextTimeout = null;
      }
      this.isLongPress = false;
    },
    getUrl() {
      if (this.hash) {
        return `${globalVars.baseURL}public/share/${this.hash}/${url.encodedPath(this.path)}`;
      }
      return `${globalVars.baseURL}files/${encodeURIComponent(this.source)}${url.encodedPath(this.path)}`;
    },
    /** @param {MouseEvent} event */
    onRightClick(event) {
      event.preventDefault(); // Prevent default context menu
      if (this.updateGlobalState) {
        // If one or fewer items are selected, reset the selection
        if (!state.multiple && getters.selectedCount() < 2) {
          mutations.resetSelected();
          mutations.addSelected(this.index);
        }
      } else {
        // Build full item object similar to Search.vue
        const selectedItem = {
          name: this.name,
          isDir: this.isDir,
          source: this.source,
          type: this.type,
          size: this.size,
          modified: this.modified,
          created: this.created,
          hasPreview: this.hasPreview,
          metadata: this.metadata,
          hasDuration: this.hasDuration,
          hash: this.hash,
          pinned: this.pinned,
          path: this.path,
          url: this.path,
          index: this.index,
          heldSelected: state.selected.filter((entry) => typeof entry === "number"), // keeps the main listing highlighted while this item owns state.selected
        };
        mutations.resetSelected();
        mutations.addSelected(selectedItem);
      }
      if (this.disableContextMenu) {
        return;
      }
      mutations.showPrompt({
        name: "ContextMenu",
        props: {
          posX: event.clientX,
          posY: event.clientY,
          showLimitedOptions: this.showLimitedOptions,
        },
      });
    },
    /** @param {DragEvent} event */
    dragLeave(event) {
      // Only reset visual state for internal drags
      const isInternal = Array.from(event.dataTransfer.types).includes(
        "application/x-filebrowser-internal-drag"
      );
      if (isInternal) {
        this.isDraggedOver = false;
      }
    },
    /** @param {DragEvent} event */
    dragStart(event) {
      if (this.updateGlobalState) {
        if (state.selected.indexOf(this.index) === -1) {
          mutations.resetSelected();
          mutations.addSelected(this.index);
        }
      } else {
        // Emit selection event for local handling
        if (!this.localSelected) {
          this.$emit('item-select', { index: this.index, selected: true });
        }
      }
      if (event.dataTransfer) {
        event.dataTransfer.setData(
          "application/x-filebrowser-internal-drag",
          "true"
        );
      }
    },
    /** @param {DragEvent} event */
    dragOver(event) {
      if (!this.canDrop) return;

      // Only allow internal drags (from filebrowser items), not external files from desktop
      const isInternal = Array.from(event.dataTransfer.types).includes(
        "application/x-filebrowser-internal-drag"
      );

      if (!isInternal) return;

      event.preventDefault();
      this.isDraggedOver = true;
    },
    dragEnd() {
      this.isDraggedOver = false;
    },
    /** @param {DragEvent} event */
    async drop(event) {
      this.isDraggedOver = false;
      if (!this.canDrop) return;

      // Only allow internal drags (from filebrowser items), not external files from desktop
      const isInternal = Array.from(event.dataTransfer.types).includes(
        "application/x-filebrowser-internal-drag"
      );

      if (!isInternal) {
        // Don't handle external drags - let the parent ListingView handle them
        return;
      }

      // Only stop propagation if we're actually going to handle this drop (moving files into a folder)
      event.preventDefault();
      event.stopPropagation();

      let items = [];
      for (const i of state.selected) {
        const item = getObjectProperty(state.req.items, i);
        if (!item) continue;
        items.push({
          from: item.path,
          fromSource: item.source,
          to: url.joinPath(this.path, item.name),
          toSource: this.source,
          name: item.name,
          isDir: item.type === 'directory',
        });
      }

      // Filter out items being dropped onto themselves or into their own subdirectories
      items = items.filter(item => {
        // Skip if source and destination are the same
        if (item.from === item.to) {
          return false;
        }

        // Skip if trying to move a directory into itself
        // Check if the destination path would be within the source path
        const fromPath = item.from;
        const destinationDir = this.path;

        // If destination dir is the same as or contains the source path, skip
        return !(fromPath === destinationDir || fromPath.startsWith(`${destinationDir}/`));
      });

      // If all items were filtered out, silently skip the operation
      if (items.length === 0) {
        return;
      }

      const checkAction = async () => {
        if (getters.isShare()) {
          return await resourcesApi.fetchFilesPublic(this.path, state.shareInfo.hash);
        } else {
          return await resourcesApi.fetchFiles(this.source, this.path);
        }
      }
      const response = await checkAction();
      const conflict = checkConflict(items, response?.items || [] );

      /**
       * @param {boolean} overwrite
       * @param {boolean} rename
       */
      const action = async (overwrite, rename) => {
        // Show move prompt with operation in progress
        mutations.showPrompt({
          name: "move",
          props: {
            operationInProgress: true,
          },
        });

        try {
          if (getters.isShare()) {
            await resourcesApi.moveCopyPublic(state.shareInfo.hash, items, "move", overwrite, rename);
          } else {
            await resourcesApi.moveCopy(items, "move", overwrite, rename);
          }
          // Notification to move into the folder
          const buttonProps = {
            icon: "folder",
            buttons: [
              goToItemNotificationButton(
                this.$t("buttons.goToItem"),
                this.source,
                this.path,
                getters.isShare()
              ),
            ],
          };
          notify.showSuccess(this.$t("prompts.moveSuccess"), buttonProps);
          // Close the prompt after successful operation and reload items for reflect the changes
          mutations.closeTopPrompt();
          mutations.setReload(true);
        } catch (error) {
          mutations.closeTopPrompt();
          notifyMoveCopyFailure(error);
        }
      };

      if (conflict) {
        mutations.showPrompt({
          name: "replace-rename",
          pinned: true,
          /**
           * @param {Event} confirmEvent
           * @param {string} option
           */
          confirm: async (confirmEvent, option) => {
            const overwrite = option === "overwrite";
            const rename = option === "rename";

            confirmEvent.preventDefault();
            mutations.closeTopPrompt();
            try {
              await action(overwrite, rename);
            } catch (error) {
              notifyMoveCopyFailure(error);
            }
          },
        });
        return;
      }

      try {
        await action(false, false);
      } catch (error) {
        notifyMoveCopyFailure(error);
      }
    },
    /** @param {TouchEvent} event */
    addSelected(event) {
      if (!state.isSafari) {
        return;
      }
      if (event.type !== "touchstart") {
        return;
      }
      const touch = event.touches[0];
      this.touchStartX = touch.clientX;
      this.touchStartY = touch.clientY;
      this.isLongPress = false; // Reset state
      this.isSwipe = false; // Reset swipe detection
      if (state.multiple) {
        return;
      }
      this.contextTimeout = setTimeout(() => {
        if (!this.isSwipe) {
          // Only reset selection if this item is not already selected
          // This prevents resetting selection when trying to open context menu on selected item
          if (!this.isSelected) {
            if (this.updateGlobalState) {
              mutations.resetSelected();
              mutations.addSelected(this.index);
            } else {
              this.$emit('item-select', { index: this.index, selected: true });
            }
          }
        }
      }, 500);
    },
    /** @param {MouseEvent} event */
    click(event) {
      if (event.button === 0) {
        // Left-click
        event.preventDefault();
        if (this.quickNav) {
          this.open();
        }
      }

      if (
        !state.user?.singleClick &&
        getters.selectedCount() !== 0 &&
        event.button === 0
      ) {
        event.preventDefault();
      }
      setTimeout(() => {
        this.touches = 0;
      }, 500);
      this.touches++;
      if (this.touches > 1) {
        this.open();
      }

      if (this.updateGlobalState) {
        if (event.shiftKey && this.selected.length > 0) {
          const clicked = Number(this.index);
          if (!Number.isNaN(clicked)) {
            let anchor = state.lastSelectedIndex;
            if (anchor === null) {
              anchor = state.selected.find((entry) => typeof entry === "number") ?? clicked;
            }
            let fi = Math.min(anchor, clicked);
            const la = Math.max(anchor, clicked);
            const range = [];
            for (; fi <= la; fi++) {
              range.push(fi);
            }
            mutations.setSelected(range);
            return;
          }
        }

        if (this.selected.indexOf(this.index) !== -1) {
          if (event.ctrlKey || event.metaKey) {
            mutations.removeSelected(this.index);
            mutations.setLastSelectedIndex(this.index);
            return;
          }
          // In multiple selection mode, clicking an already selected item should deselect it
          if (state.multiple) {
            mutations.removeSelected(this.index);
            mutations.setLastSelectedIndex(this.index);
            return;
          }

          if (this.selected.length > 1) {
            mutations.resetSelected();
            mutations.addSelected(this.index);
            mutations.setLastSelectedIndex(this.index);
            return;
          }
          // Single-select: clicking the only selected item again should deselect it.
          // ListingView's clickClear only runs when the click target is a child element,
          // but list/compact rows are full-width <a> tags so clicks often hit the anchor directly.
          mutations.resetSelected();
          if (event.currentTarget instanceof HTMLElement) {
            event.currentTarget.blur();
          }
          return;
        }

        if (
          !state.user?.singleClick &&
          !event.ctrlKey &&
          !event.metaKey &&
          !event.shiftKey &&
          !state.multiple
        ) {
          mutations.resetSelected();
        }
        mutations.addSelected(this.index);
        mutations.setLastSelectedIndex(this.index);
      } else {
        // Local selection handling - emit events instead of updating global state
        if (event.shiftKey) {
          // Shift-click: select range (emit event for parent to handle)
          this.$emit('select-range', {
            startIndex: state.lastSelectedIndex !== null ? state.lastSelectedIndex : this.index,
            endIndex: this.index
          });
          return;
        }

        // Always toggle - parent component will handle the toggle logic
        // Just emit the index, parent will check current state and toggle
        this.$emit('item-select', { index: this.index });
      }
    },
    open() {
      // Don't navigate if updateGlobalState is false (component is being used as a picker/selector)
      if (!this.updateGlobalState) {
        return;
      }

      // Check if state.req.items exists and has the item at this index
      // This prevents errors when ListingItem is used outside of the main file listing (e.g., duplicate finder)
      if ((state.route.path || "").startsWith("/tools/advancedSearch")) {
        state.pendingHighlight = { path: this.path, source: this.source };
        if (state.searchResults) {
          state.searchResults.sorting = { ...getters.sorting() };
        }
        mutations.setPreviousHistoryItem({
          name: this.name,
          source: this.source,
          path: this.path,
          returnTo: state.route.fullPath,
        });
      } else {
        if (state.previousHistoryItem?.returnTo) {
          mutations.setPreviousHistoryItem(null);
        }
        const currentItem = getObjectProperty(state.req.items, this.index);
        if (currentItem) {
          state.pendingHighlight = {
            path: `${state.req.path.replace(/\/+$/, "")}/${currentItem.name}`,
            source: state.req.source,
          };
        }
      }
      url.goToItem(this.source, this.path, null, false, getters.isShare());
    },
  },
};
</script>

<style>
.download-icon {
  cursor: pointer;
  color: var(--surfaceSecondary);
}

.icon-download {
  font-size: 0.5em;
}

.listing-item {
  -webkit-touch-callout: none; /* Disable the default long press preview */
}

.listing-item.pinned-item {
  border-color: color-mix(in srgb, var(--primaryColor) 35%, transparent);
}

/* Ensure items maintain their height while offscreen content is skipped */
.listing-item > div {
  min-height: 1em; /* Forces layout calculation even with hidden content */
}

.hiddenFile {
  opacity: 0.5;
}

.activebutton {
  height: 10em;
}

.iconActive {
  font-size: 6em !important;
}

.activetitle {
  width: 9em !important;
  margin-right: 1em !important;
}

.half-selected {
  border-width: var(--borderWidth) !important;
  border-color: var(--primaryColor) !important;
  border-style: solid !important;
}
</style>
