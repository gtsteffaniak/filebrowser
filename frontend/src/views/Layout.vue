<template>
  <div :class="{ 'sidebar-overlay': floatingSidebar }" @dragover.prevent @drop.prevent>
    <Teleport :to="fullscreenHost" :disabled="!fullscreenHost">
      <transition name="overlay-fade">
        <div v-show="showOverlay" @contextmenu.prevent="resetItems" @click="resetItems" tabindex="-1" @pointermove.stop @pointerup.stop @focusin.stop class="overlay" data-interactive :class="{ 'overlay-menu': menuOnlyOpen }"></div>
      </transition>
      <transition name="overlay-fade">
        <div v-if="overlayOverPrompt" @contextmenu.prevent="closeContextMenu" @click="closeContextMenu" tabindex="-1" @pointermove.stop @pointerup.stop @focusin.stop class="overlay overlay-prompt" data-interactive></div>
      </transition>
    </Teleport>
    <AppHeader />
    <sidebar v-if="!invalidShare"></sidebar>
    <Scrollbar id="main" :class="{
      moveWithSidebar: moveWithSidebar.shouldMove,
      'remove-padding-top': isOnlyOffice,
      scrollable: scrollable,
    }" :style="[moveWithSidebar.style, spaceForEditorStatusBar]">
      <shelf />
      <router-view />
    </Scrollbar>
    <prompts></prompts>
  </div>
  <Search v-if="showSearch" />
  <Notifications />
  <Toast :toasts="toasts" />
  <StatusBar :class="{ moveWithSidebar: moveWithSidebar.shouldMove }" />
  <ContextMenu v-bind="contextMenuProps"></ContextMenu>
  <Tooltip />
  <NextPrevious />
  <PopupPreview v-if="popupEnabled" />
</template>

<script>
import AppHeader from "@/components/layout/AppHeader.vue";
import Prompts from "@/components/prompts/Prompts.vue";
import Sidebar from "@/components/sidebar/Sidebar.vue";
import ContextMenu from "@/components/layout/ContextMenu.vue";
import Notifications from "@/components/ui/Notifications.vue";
import Toast from "@/components/ui/Toast.vue";
import StatusBar from "@/components/layout/StatusBar.vue";
import Scrollbar from "@/components/ui/Scrollbar.vue";
import Tooltip from "@/components/ui/tooltip/Tooltip.vue";
import NextPrevious from "@/components/files/preview/nextPrevious.vue";
import PopupPreview from "@/components/files/preview/PopupPreview.vue";
import Shelf from "@/components/layout/Shelf.vue";
import { getSources } from "@/api/access.ts";
import { getSettingsSources } from "@/api/settings.ts";
import { state, getters, mutations } from "@/store/index.ts";
import { router } from "@/router/index.ts";
import { useFullscreen } from "@/composables/preview/useFullscreen.ts";
import { events, notify } from "@/notify/index.ts";
import { generateRandomCode } from "@/utils/users/auth.ts";
import { globalVars } from "@/utils/config/constants.ts";
import { syncDocumentTheme, syncEventTheme } from "@/utils/ui/theme.ts";
import Search from "@/components/layout/Search.vue";

export default {
  name: "layout",
  setup() {
    return { fullscreenHost: useFullscreen() };
  },
  components: {
    ContextMenu,
    Notifications,
    Toast,
    StatusBar,
    AppHeader,
    Sidebar,
    Prompts,
    Scrollbar,
    Tooltip,
    NextPrevious,
    PopupPreview,
    Shelf,
    Search,
  },
  data() {
    return {
      showContexts: true,
      dragCounter: 0,
      width: window.innerWidth,
      itemWeight: 0,
      toasts: [],
    };
  },
  mounted() {
    if (getters.eventTheme() === "halloween") {
      document.documentElement.style.setProperty("--primaryColor", "var(--icon-orange)");
    } else if (state.user.themeColor) {
      document.documentElement.style.setProperty("--primaryColor", state.user.themeColor);
    }
    if (!state.sessionId) {
      mutations.setSession(generateRandomCode(8));
    }
    // Set up toast callback (sync any toasts that were queued before Layout mounted, e.g. OTP on login)
    notify.setToastUpdateCallback((toasts) => {
      this.toasts = toasts;
    });
    this.toasts = notify.getToasts();
    notify.showPendingToast();
    this.reEval()
    this.initialize();
  },
  computed: {
    showSearch() {
      return getters.isLoggedIn() && getters.currentView() === "listingView" && !getters.isShare();
    },
    isOnlyOffice() {
      return ["onlyOfficeEditor", "wopiEditor"].includes(getters.currentView());
    },
    invalidShare() {
      return getters.isShare() && getters.isInvalidShare();
    },
    scrollable() {
      return getters.isScrollable();
    },
    isLoggedIn() {
      return getters.isLoggedIn();
    },
    moveWithSidebar() {
      const shouldMove = getters.isSidebarVisible() && getters.isStickySidebar();
      return {
        shouldMove,
        style: shouldMove ? { paddingLeft: "var(--sidebar-width)" } : {}
      };
    },
    spaceForEditorStatusBar() {
      if (getters.currentView() === 'editor') {
        const height = getters.isMobile() ? '3em' : '2.5em';
        return { paddingBottom: height };
      }
      return {};
    },
    currentPrompt() {
      return getters.currentPrompt(); // Access getter directly from the store
    },
    currentPromptName() {
      return getters.currentPromptName(); // Access getter directly from the store
    },
    req() {
      return state.req; // Access state directly from the store
    },
    user() {
      return state.user; // Access state directly from the store
    },
    showOverlay() {
      return getters.showOverlay();
    },
    sidebarWidth() {
      return getters.sidebarWidth();
    },
    floatingSidebar() {
      return getters.isSidebarVisible() && !getters.isStickySidebar() && !state.prompts.length && !state.isSearchActive;
    },
    // True while the only thing open is a context/overflow menu (no dialog underneath).
    menuOnlyOpen() {
      return (
        state.prompts.length > 0 &&
        state.prompts.every((prompt) => prompt.name === "ContextMenu" || prompt.name === "OverflowMenu")
      );
    },
    overlayOverPrompt() {
      if (getters.currentPromptName() !== "ContextMenu") return false;
      return state.prompts.length > 1 || state.isSearchActive;
    },
    isDarkMode() {
      return getters.isDarkMode();
    },
    currentView() {
      return getters.currentView();
    },
    contextMenuProps() {
      const prompt = getters.currentPrompt();
      if (prompt?.name === "ContextMenu") {
        return prompt.props || {};
      }
      return {};
    },
    popupEnabled() {
      if (!state.user || state.user?.username === "") {
        return false;
      }
      return getters.previewPerms().popup;
    },
  },
  watch: {
    $route() {
      this.reEval()
    },
    isDarkMode: {
      immediate: true,
      handler(dark) {
        syncDocumentTheme(dark);
      },
    },
    sidebarWidth: {
      immediate: true,
      handler(width) {
        document.documentElement.style.setProperty("--sidebar-width", `${width}em`);
      },
    },
  },
  methods: {
    async showZeroSourceWelcome() {
      if (!state.user?.permissions?.admin) {
        mutations.showPrompt({
          name: "generic",
          pinned: true,
          props: {
            title: this.$t("prompts.firstLoadTitle"),
            body: this.$t("prompts.noSourcesBody"),
            buttons: [
              {
                label: this.$t("general.acknowledge"),
                action: () => {
                  mutations.closeTopPrompt();
                },
              },
            ],
          },
        });
        return;
      }
      let sources = [];
      try {
        const catalog = await getSources();
        sources = catalog.sources || [];
      } catch (e) {
        console.error(e);
        mutations.showPrompt({
          name: "generic",
          pinned: true,
          props: {
            title: this.$t("prompts.adminNoAccessTitle"),
            body: String(e?.message || e),
            buttons: [
              {
                label: this.$t("general.retry"),
                action: () => {
                  mutations.closeTopPrompt();
                  void this.showZeroSourceWelcome();
                },
              },
            ],
          },
        });
        return;
      }
      const totalBindings = sources.reduce((n, s) => n + (s.bindingCount || 0), 0);
      const firstSource = sources.find((s) => s.bindingCount === 0)?.name || sources[0]?.name || "";
      if (totalBindings === 0) {
        mutations.showPrompt({
          name: "generic",
          pinned: true,
          props: {
            title: this.$t("prompts.adminNoAccessTitle"),
            body: this.$t("prompts.adminNoAccessBody"),
            buttons: [
              {
                label: this.$t("general.cancel"),
                className: "button--grey",
                action: () => {
                  mutations.closeTopPrompt();
                },
              },
              {
                label: this.$t("access.setUpAccess"),
                action: () => {
                  mutations.closeTopPrompt();
                  this.openSourceBinding(firstSource);
                },
              },
            ],
          },
        });
        return;
      }
      mutations.showPrompt({
        name: "generic",
        pinned: true,
        props: {
          title: this.$t("prompts.adminNoBrowseTitle"),
          body: this.$t("prompts.adminNoBrowseBody"),
          buttons: [
            {
              label: this.$t("general.cancel"),
              className: "button--grey",
              action: () => {
                mutations.closeTopPrompt();
              },
            },
            {
              label: this.$t("access.manageAccess"),
              action: () => {
                mutations.closeTopPrompt();
                void router.push({ path: "/settings", hash: "#users-access" }, () => {});
              },
            },
          ],
        },
      });
    },
    openSourceBinding(sourceName) {
      mutations.showPrompt({
        name: "source-binding",
        props: {
          initialSource: sourceName,
          suggestedGroup: sourceName,
        },
      });
    },
    reEval() {
      mutations.setPreviewSource("");
      if (!getters.isLoggedIn()) {
        return;
      }
      const currentView = getters.currentView()
      const currentPrompt = getters.currentPromptName();
      if (currentPrompt !== "success" && currentPrompt !== "generic") {
        mutations.closeTopPrompt();
      }
      if (window.location.hash === "" && currentView === "listingView" || currentView === "share") {
        const element = document.querySelector("#main");
        if (element) {
          element.scrollTop = 0;
        }
      }
    },
    async initialize() {
      if (!getters.isLoggedIn()) {
        return;
      }
      const maxUploads = state.user.fileLoading?.maxConcurrentUpload || 0;
      if (maxUploads > 10 || maxUploads < 1) {
        mutations.setMaxConcurrentUpload(1);
      }
      // Public share routes are served without nginx basic auth; skip protected-only APIs.
      if (getters.isShare()) {
        return;
      }
      const sourceinfo = await getSettingsSources();
      mutations.updateSourceInfo(sourceinfo);
      syncEventTheme(getters.eventTheme() === "halloween");
      if (state.user.permissions.realtime) {
        events.startSSE();
      }
      const sourceCount = Object.keys(state.sources?.info || {}).length;
      if (sourceCount === 0 && getters.isLoggedIn() && !getters.isShare() && !globalVars.noAuth) {
        await this.showZeroSourceWelcome();
      }
      if (state.user.showFirstLogin && !globalVars.noAuth) {
          mutations.showPrompt({
            name: "generic",
            pinned: true,
            props: {
              title: this.$t("prompts.firstLoadTitle"),
              body: this.$t("prompts.firstLoadBody"),
              buttons: [
                {
                  label: this.$t("general.acknowledge"),
                  action: () => {
                    void mutations.updateCurrentUser({
                      showFirstLogin: false,
                    });
                    mutations.closeTopPrompt();
                  },
                },
              ],
            },
          });
        }
      await this.$nextTick();
      if (getters.eventTheme() !== "halloween" || localStorage.getItem("seenHalloweenMessage")) {
        return;
      }
      mutations.showPrompt({
        name: "generic",
        pinned: true,
        props: {
          title: this.$t("prompts.halloweenTitle"),
          body: this.$t("prompts.halloweenBody"),
          buttons: [
            {
              label: this.$t("general.acknowledge"),
              action: () => {
                localStorage.setItem("seenHalloweenMessage", "true");
                mutations.closeTopPrompt();
              },
            },
            {
              label: this.$t("general.disable"),
              action: () => {
                mutations.disableEventThemes();
                localStorage.setItem("seenHalloweenMessage", "true");
                mutations.closeTopPrompt();
              },
              primary: true,
            },
          ],
        },
      });
    },
    resetItems() {
      mutations.closeSidebar();
      mutations.closeHovers();
      mutations.setSearch(false);
    },
    closeContextMenu() {
      const prompt = getters.currentPrompt();
      if (prompt?.name === "ContextMenu") {
        mutations.closeTopPrompt(prompt.id);
      }
    },
  },
};
</script>

<style>
.scrollable {
  overflow: scroll !important;
}

.remove-padding-top {
  padding-top: 0 !important;
}

.sidebar-overlay header.flexbar {
  z-index: 5;
  transition: z-index 0s;
}

#main {
  overflow: unset;
  scrollbar-width: none;
  transition: padding-left 0.22s cubic-bezier(0.2, 0, 0, 1);
  color: var(--textPrimary);
}

#main::-webkit-scrollbar {
  display: none;
}

#main>div {
  height: 100%;
}
</style>
