<template>
  <header v-if="!isOnlyOffice" :class="['flexbar']" :inert="overlayShown">
    <action
      v-if="!disableNavButtons"
      class="nav-toggle-button button"
      icon="close_back"
      :label="$t('general.close')"
      :disabled="isDisabledMultiAction"
      @action="multiAction"
    />
    <div class="search-bar-container"
         v-if="showSearch && !isSearchActive" @click="openSearch" >
      <i class="material-symbols">search</i>
      <input
        type="text"
        id="search-bar-input"
        :placeholder="$t('general.search', { suffix: '...' })"
        readonly
      />
    </div>
    <title v-if="!showSearch" class="topTitle">{{ getTopTitle }}</title>
    <div class="header-end">
      <action
        v-if="trashSource && !disableNavButtons"
        class="trash-button button"
        icon="delete"
        :label="$t('trash.title')"
        @action="openTrash"
      />
      <action
        v-if="showHeaderSwitchView && !disableNavButtons"
        class="menu-button button"
        :icon="viewIcon"
        :label="viewModeActionLabel"
        @action="switchView"
        :disabled="viewModeChangeLocked"
      />
      <template v-else>
        <action
          class="overflow-menu-button button"
          :icon="iconName"
          :disabled="noItems || isSidebarFloating"
          @click="toggleOverflow"
        />
      </template>
    </div>
  </header>
</template>

<script>
import { router } from "@/router/index.ts";
import { getters, state, mutations } from "@/store/index.ts";
import Action from "@/components/layout/Action.vue";
import { globalVars } from "@/utils/config/constants.ts";
import url from "@/utils/files/url.js";

export default {
  name: "AppHeader",
  components: {
    Action,
  },
  data() {
    return {
      viewModes: ["list", "normal", "icons"],
    };
  },
  computed: {
    getTopTitle() {
      if (getters.isSettings()) {
        return this.$t("general.settings");
      }
      if (getters.isShare()) {
        if (state.req?.type === "directory" || state.shareInfo?.shareType === "upload") {
          return state.shareInfo?.title;
        }
        return state.req.name;
      }
      const currentTool = getters.currentTool();
      if (currentTool) {
        return currentTool.name;
      }
      return state.req.name;
    },
    disableNavButtons() {
      const isShare = getters.isShare();
      const regularDisabled = globalVars.disableNavButtons && this.isListingView;
      const shareDisabled = isShare && state.shareInfo?.hideNavButtons && getters.currentView() === "listingView";
      const uploadShare = isShare && state.shareInfo?.shareType === "upload"
      return regularDisabled || shareDisabled || uploadShare;
    },
    isOnlyOffice() {
      return ["onlyOfficeEditor", "wopiEditor"].includes(getters.currentView());
    },
    isListingView() {
      return getters.currentView() === "listingView";
    },
    isAdvancedSearchRoute() {
      return (state.route?.path || "") === "/tools/advancedSearch";
    },
    showHeaderSwitchView() {
      return this.isListingView || this.isAdvancedSearchRoute;
    },
    /** Source whose trash the header button opens, empty when there is none to show. */
    trashSource() {
      if (!this.isListingView || getters.isShare()) {
        return "";
      }
      const source = state.req?.source || state.sources.current;
      const available = state.sources.info[source]?.trashEnabled && getters.sourcePermissions(source).view;
      return available ? source : "";
    },
    iconName() {
      return getters.currentPromptName() === "OverflowMenu"
        ? "keyboard_arrow_up"
        : "more_vert";
    },
    viewIcon() {
      const icons = {
        list: "view_list",
        compact: "view_list",
        normal: "view_module",
        gallery: "grid_view",
      };
      return icons[getters.viewMode()] || "grid_view";
    },
    isShare() {
      return getters.isShare();
    },
    isSidebarFloating() {
      return getters.isSidebarVisible() && !getters.isStickySidebar();
    },
    noItems() {
      return !state.contextMenuHasItems && !getters.isPreviewView();
    },
    showSearch() {
      return getters.isLoggedIn() && getters.currentView() === "listingView" && !getters.isShare();
    },
    isSearchActive() {
      return state.isSearchActive;
    },
    overlayShown() {
      return state.isSearchActive || getters.currentPromptName() !== "";
    },
    viewModeChangeLocked() {
      return getters.viewModeChangeLocked();
    },
    viewModeActionLabel() {
      if (this.viewModeChangeLocked) {
        return this.$t("profileSettings.enforcedByAdmin");
      }
      return this.$t("buttons.switchView");
    },
    isDisabledMultiAction() {
      const regularDisabled = getters.isStickySidebar() && getters.multibuttonState() === "menu";
      const shareDisabled = state.shareInfo?.disableSidebar && getters.multibuttonState() === "menu";
      return regularDisabled || shareDisabled;
    },
    showSwitchView() {
      return this.showHeaderSwitchView;
    },
    showSidebarToggle() {
      return getters.currentView() === "listingView";
    },
    req() {
      return state.req;
    },
    isSettings() {
      return getters.isSettings();
    },
  },
  methods: {
    openSearch() {
      if (!state.isSearchActive) {
        mutations.closeHovers();
        mutations.closeSidebar();
        mutations.resetSelected();
        mutations.setSearch(true);
        setTimeout(() => {
          document.querySelector("#search-input").focus();
        }, 100);
      }
    },
    openTrash() {
      mutations.closeHovers();
      mutations.showPrompt({ name: "trash", props: { source: this.trashSource } });
    },
    toggleOverflow() {
      if (getters.currentPromptName() === "OverflowMenu") {
        mutations.closeHovers();
      } else {
        mutations.showPrompt({ name: "OverflowMenu" });
      }
    },
    /** Match StatusBar.adjustViewMode: list vs compact, icons vs gallery from gallery size. */
    resolveViewModeForFamily(baseMode) {
      const size = state.user?.gallerySize ?? 5;
      if (baseMode === "list") {
        return size <= 3 ? "compact" : "list";
      }
      if (baseMode === "icons") {
        return size <= 4 ? "icons" : "gallery";
      }
      return baseMode;
    },
    /** Map concrete viewMode to one of the three switch-view families (list|compact → list, etc.). */
    viewModeCycleIndex(mode) {
      if (mode === "list" || mode === "compact") {
        return 0;
      }
      if (mode === "normal") {
        return 1;
      }
      if (mode === "gallery" || mode === "icons") {
        return 2;
      }
      return 1;
    },
    switchView() {
      mutations.closeHovers();
      const current = getters.viewMode();
      const cycleIndex = this.viewModeCycleIndex(current);
      const nextIndex = (cycleIndex + 1) % this.viewModes.length;
      const baseMode = this.viewModes.at(nextIndex);
      const newViewMode = this.resolveViewModeForFamily(baseMode);
      mutations.updateDisplayPreferences({ viewMode: newViewMode });
      void mutations.updateCurrentUser({ viewMode: newViewMode });
    },
    multiAction() {
      const cv = getters.currentView();

      // Check for unsaved editor changes before navigation
      if (cv === "editor" && state.editor.dirty) {
        this.showSaveBeforeExitPrompt(() => this.performNavigation(cv));
        return;
      }

      this.performNavigation(cv);
    },
    performNavigation(cv) {
      if (
        cv === "listingView" ||
        (getters.isShare() && getters.multibuttonState() !== "close") ||
        cv === "tools" ||
        (cv === "settings" && getters.isMobile())
      ) {
        mutations.toggleSidebar();
      } else {
        mutations.closeHovers();
        if (cv === "settings") {
          if (state.previousHistoryItem?.name) {
            const prev = state.previousHistoryItem;
            mutations.setPreviousHistoryItem(null);
            url.goToItem(prev.source, prev.path, prev, false, prev.isShare);
            return;
          }
          if (state.shareInfo?.hash && state.req?.source === state.shareInfo.hash) {
            url.goToItem(state.shareInfo.hash, state.req.path, {}, false, true);
            return;
          }
          // otherwise navigate to files
          void router.push({ path: "/files" });
          return;
        }
        if (getters.isPreviewView()) {
          const prev = state.previousHistoryItem;
          // Consume the remembered item: leaving it set would send the next
          // close back to this same file instead of its parent directory.
          mutations.setPreviousHistoryItem(null);
          if (prev?.name && !this.isCurrentPreviewItem(prev)) {
            url.goToItem(prev.source, prev.path, prev, false, prev.isShare);
            return;
          }
          // navigate to parent directory of current url
          const parentPath = url.removeLastDir(state.route.path);
          void router.push({ path: parentPath });
          return;
        }

        router.go(-1);
      }
    },
    /** True when a remembered history item points at the file being previewed. */
    isCurrentPreviewItem(item) {
      const current = state.req;
      if (!item?.path || !current?.path || item.returnTo) return false;
      return item.source === current.source && item.path === current.path;
    },
    showSaveBeforeExitPrompt(onConfirmAction) {
      mutations.showPrompt({
        name: "SaveBeforeExit",
        pinned: true,
        confirm: async () => {
          // Save and exit - trigger the save action
          // If save fails, this will throw and be caught by SaveBeforeExit component
          if (!state.editor.saveHandler) {
            throw new Error("No editor save handler registered");
          }
          await state.editor.saveHandler();
          mutations.setEditorDirty(false);
          onConfirmAction();
        },
        discard: () => {
          // Discard changes and exit
          mutations.setEditorDirty(false);
          onConfirmAction();
        },
        cancel: () => {
          // Keep editing - do nothing
        },
      });
    },
  },
};
</script>

<style scoped>
header button:hover {
  box-shadow: unset !important;
}

header {
  background-color: var(--panel-bg);
  backdrop-filter: var(--panel-blur);
  color: var(--textPrimary);
}

:deep(.action.nav-toggle-button .line),
:deep(.action.menu-button),
:deep(.action.overflow-menu-button) {
  stroke: #546e7a;
  color: #546e7a;
}


.search-bar-container {
  display: flex;
  align-items: center;
  background-color: color-mix(in srgb, var(--surfaceSecondary) 75%, transparent);
  border-radius: var(--borderRadius);
  padding: 0.5em 0.75em;
  transition: background-color 0.2s ease;
  gap: 0.5em;
  min-width: 35em;
  max-width: 300px;
  flex: 1;
  height: 3em;
  box-sizing: border-box;
}

.search-bar-container:hover {
  filter:brightness(1.15);
}

#search-bar-input {
  background: transparent;
  border: none;
  outline: none;
  color: rgb(255 255 255 / 90%);
  width: 100%;
  font-size: 0.95em;
  user-select: none;
}

@media (width <= 768px) {
  .search-bar-container {
    min-width: unset;
    max-width: 60%;
  }
}

.search-bar-container .material-symbols {
  font-size: 1.25em;
  user-select: none;
}

#search-bar-input::placeholder {
  color: gray;
}

</style>
