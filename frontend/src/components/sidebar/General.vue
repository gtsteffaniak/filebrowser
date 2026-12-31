<template>
  <div class="card headline-card">
    <div v-if="isDataLoaded && shouldShowLogin" class="card-wrapper user-card" :class="{ 'extra-padding': !disableQuickToggles }">
      <div v-if="settingsAllowed" class="inner-card user-card__profile">
        <a href="/settings#profile-main" class="person-button action button"
          @click.prevent="navigateTo('/settings', '#profile-main')"
          @mouseenter="showTooltip($event, $t('index.settingsHover'))" @mouseleave="hideTooltip">
          <i class="material-symbols person-button__icon">person</i>
          <span class="person-button__name">{{ user.username }}</span>
          <i aria-label="settings" class="material-symbols person-button__icon">settings</i>
        </a>
      </div>
      <div v-else-if="user.username === 'anonymous' && shouldShowLogin" @click="navigateToLogin"
        class="inner-card user-card__profile">
        <button type="button" class="person-button action button" aria-label="Login">
          <i class="material-symbols-outlined">login</i> {{ $t("general.login") }}
        </button>
      </div>
      <div v-else-if="user.username !== 'anonymous'" class="inner-card user-card__profile">
        <button class="person-button action button" type="button">
          <i class="material-symbols person-button__icon">person</i>
          <span class="person-button__name">{{ user.username }}</span>
        </button>
      </div>

      <div class="inner-card" v-if="canLogout" @click="logout">
        <button type="button" aria-label="logout-button" class="logout-button action button"
          @mouseenter="showTooltip($event, $t('general.logout'))" @mouseleave="hideTooltip">
          <i class="material-symbols">exit_to_app</i>
        </button>
      </div>
    </div>

    <div v-if="!disableQuickToggles" class="card-wrapper" @mouseleave="hideTooltip">
      <div class="quick-toggles" :class="{ 'extra-padding': hasCreateOptions || isAdvancedSearch }">
        <div class="clickable" :class="{ active: user?.singleClick }" @click="toggleClick"
          @mouseenter="showTooltip($event, $t('index.toggleClick'))" @mouseleave="hideTooltip" v-if="!isInvalidShare">
          <i class="material-symbols">ads_click</i>
        </div>
        <div aria-label="Toggle Theme" v-if="darkModeTogglePossible" class="clickable"
          :class="{ active: isDarkMode }" @click="cycleDarkMode"
          @mouseenter="showTooltip($event, darkModeTooltip)" @mouseleave="hideTooltip">
          <i class="material-symbols">{{ darkModeIcon }}</i>
        </div>
        <div class="clickable" :class="{ active: isStickySidebar }" @click="toggleSticky"
          @mouseenter="showTooltip($event, $t('index.toggleSticky'))" @mouseleave="hideTooltip" v-if="!isMobile">
          <i class="material-symbols">push_pin</i>
        </div>
      </div>
    </div>

    <!-- Sidebar file actions -->
    <transition v-if="shareInfo.shareType !== 'upload'" :css="false" @enter="collapseEnter" @leave="collapseLeave">
      <div v-if="showFileActions" class="card-wrapper">
        <button type="button" @click="openContextMenu" aria-label="File-Actions" data-testid="file-actions-button" class="action file-actions">
          <i class="material-symbols">add</i>
          {{ $t("sidebar.fileActions") }}
        </button>
      </div>
    </transition>
    <!-- Hidden marker for tests to detect when file actions should be available -->
    <div v-if="isDataLoaded && isListingView && shareInfo.shareType !== 'upload'"
         data-testid="file-actions-ready"
         style="display: none;"
         :data-hidden="hideSidebarFileActions">
    </div>
  </div>

  <!-- Sidebar Links Component (replaces sources) -->
  <SidebarLinks />
</template>

<script>
import { logout } from "@/utils/users/auth.ts";
import { globalVars } from "@/utils/config/constants.ts";
import { state, getters, mutations } from "@/store/index.ts";
import {
  hideInteractiveTooltip,
  showHoverTooltip,
} from "@/utils/ui/tooltipHelp.ts";
import SidebarLinks from "./Links.vue";
import url from "@/utils/files/url.ts";
import { normalizeDarkMode } from "@/utils/ui/theme.ts";
import { collapseEnter, collapseLeave } from "@/utils/ui/transitions.ts";

/** @typedef {import("@/utils/ui/tooltipHelp.ts").TooltipEventSource} TooltipEventSource */

export default {
  name: "SidebarGeneral",
  components: {
    SidebarLinks,
  },
  data() {
    return {};
  },
  computed: {
    // Check if data is loaded before showing user info
    isDataLoaded() {
      if (getters.isShare()) {
        // For shares, wait for shareInfo to be loaded
        return state.shareInfo !== null && state.shareInfo !== undefined;
      }
      // For regular files, user should be loaded
      return state.user !== null && state.user !== undefined;
    },
    hasCreateOptions() {
      if (getters.isShare()) {
        return state.shareInfo?.allowCreate === true
      }
      const global = getters.globalPermissions();
      return getters.sourcePermissions().create || global.share || global.admin;
    },
    shareInfo: () => state.shareInfo,
    disableQuickToggles: () => state.user?.disableQuickToggles,
    hideSidebarFileActions() {
      return state.user?.hideSidebarFileActions || getters.isInvalidShare() || !this.hasCreateOptions;
    },
    isAdvancedSearch: () => getters.currentTool()?.component === "AdvancedSearch",
    showFileActions() {
      // Advanced search offers the actions for the selected results (not create), so it doesn't depend on create permissions.
      if (this.isAdvancedSearch) {
        return !state.user?.hideSidebarFileActions && !getters.isShare();
      }
      return !this.hideSidebarFileActions && this.isListingView;
    },
    settingsAllowed: () => !state.user?.disableSettings,
    isSettings: () => getters.isSettings(),
    isStickySidebar: () => getters.isStickySidebar(),
    isMobile: () => getters.isMobile(),
    isInvalidShare: () => getters.isInvalidShare(),
    isListingView: () => getters.currentView() === "listingView",
    user: () => (state.user || {username: 'anonymous'}),
    isShare: () => getters.isShare(),
    active: () => getters.isSidebarVisible(),
    canLogout: () => !globalVars.noAuth && state.user?.username !== 'anonymous',
    route: () => state.route,
    realtimeActive: () => state.realtimeActive,
    darkModeTogglePossible: () => state.shareInfo?.enforceDarkLightMode !== "dark" && state.shareInfo?.enforceDarkLightMode !== "light",
    isDarkMode: () => getters.isDarkMode(),
    darkModeIcon() {
      const icons = { auto: "routine", light: "light_mode", dark: "dark_mode" };
      return icons[normalizeDarkMode(state.user?.darkMode)];
    },
    darkModeTooltip() {
      const labels = {
        auto: this.$t("profileSettings.darkModeSystem"),
        light: this.$t("profileSettings.darkModeLight"),
        dark: this.$t("profileSettings.darkModeDark"),
      };
      const mode = labels[normalizeDarkMode(state.user?.darkMode)];
      return `${this.$t("index.toggleDark")} — ${mode}`;
    },
    shouldShowLogin() {
      if (getters.isShare()) {
        // Don't show login until shareInfo is fully loaded
        if (state.shareInfo?.disableLoginOption) {
          return false;
        }
      }
      return true;
    },
  },
  watch: {
    route() {
      if (!getters.isLoggedIn()) {
        return;
      }
      if (!this.isStickySidebar && !state.shareInfo?.singleFileShare) {
        mutations.closeSidebar();
      }
    },
  },
  methods: {
    openContextMenu() {
      // In advanced search the menu acts on the current selection of results, so keep it.
      if (this.isAdvancedSearch) {
        mutations.showPrompt({ name: "ContextMenu", props: { showCentered: true } });
        return;
      }
      // Listing: keep the caller's selection — `createOnly` already makes the menu
      // act on nothing but create options (Kurami32: wiping it lost the selection
      // on mobile when using the actions menu).
      mutations.showPrompt({
        name: "ContextMenu",
        props: {
          showCentered: true,
          createOnly: true,
        },
      });
    },
    checkLogin() {
      return getters.isLoggedIn() && !getters.routePath().startsWith("/share");
    },
    toggleClick() {
      void mutations.updateCurrentUser({ singleClick: !state.user.singleClick });
    },
    cycleDarkMode() {
      mutations.cycleDarkMode();
    },
    toggleSticky() {
      // keep sidebar open if disabling sticky sidebar
      if (!state.showSidebar && state.user.stickySidebar) {
        mutations.toggleSidebar();
      }
      void mutations.updateCurrentUser({ stickySidebar: !state.user.stickySidebar });
    },
    navigateTo(path,hash) {
      mutations.setPreviousHistoryItem({
        name: state.req.name,
        source: state.req.source,
        path: state.req.path,
        isShare: getters.isShare()
      });
      this.$router.push({ path: path, hash: hash });
      mutations.closeTopPrompt();
    },
    navigateToLogin() {
      this.$router.push({ path: "/login", query: { redirect: this.$route.path } });
    },
    // Show the help overlay
    help() {
      mutations.showPrompt("help");
    },

    // Logout the user
    async logout() {
      const isShare = getters.isShare();
      let sharePath;

      if (isShare && state.shareInfo?.hash) {
        const shareBase = `${globalVars.baseURL}public/share/${state.shareInfo.hash}`;
        const subPath = state.req?.path && state.req.path !== '/'
          ? url.removeLeadingSlash(state.req.path)
          : '';
        sharePath = subPath ? `${shareBase}/${url.encodedPath(subPath)}` : shareBase;
      }
      await logout(sharePath);
    },
    collapseEnter,
    collapseLeave,
    /**
     * @param {TooltipEventSource} event
     * @param {string} [text]
     * @returns {void}
     */
    showTooltip(event, text) {
      if (text) {
        showHoverTooltip(text, event);
      }
    },
    hideTooltip() {
      hideInteractiveTooltip();
    },
  },
};
</script>

<style src="@/css/components/SidebarGeneral.css"></style>
