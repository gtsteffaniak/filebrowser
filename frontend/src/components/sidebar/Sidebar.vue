<template>
  <nav
    id="sidebar"
    :class="{ active: active, 'behind-overlay': behindOverlay, 'scrollable': isSettings }"
    :style="{ width: 'var(--sidebar-width)', translate: active ? 'none' : '-100%' }"
  >
    <div v-if="shouldShow" class="button release-banner">
      <a :href="releaseUrl">{{ $t("sidebar.updateIsAvailable") }}</a>
      <i
        @click="setSeenUpdate"
        @keydown.enter.prevent="setSeenUpdate"
        @keydown.space.prevent="setSeenUpdate"
        role="button"
        tabindex="0"
        aria-label="close-banner"
        class="material-symbols"
      >close</i>
    </div>
    <div v-if="showPwaInstall" class="button release-banner">
      <a @click="installPwa">{{ $t("pwa.install") }}</a>
      <i
        @click="dismissPwaInstall"
        @keydown.enter.stop.prevent="dismissPwaInstall"
        @keydown.space.stop.prevent
        @keyup.space="dismissPwaInstall"
        role="button"
        tabindex="0"
        aria-label="close-banner"
        class="material-symbols"
      >close</i>
    </div>
    <SidebarSettings v-if="isSettings"></SidebarSettings>
    <SidebarGeneral v-if="!isSettings"></SidebarGeneral>
    <div class="buffer"></div>
    <div v-if="!isSettings" class="credits">
      <span v-for="item in externalLinks" :key="item.title">
        <a
          v-if="item.url === 'help prompt'"
          href="#help"
          @click.prevent="help"
          :title="$t('general.help')"
          >{{ $t("general.help") }}</a
        >
        <a v-else :href="item.url" target="_blank" :title="item.title">{{
          item.text
        }}</a>
      </span>
      <span v-if="name !== ''">
        <h4 style="margin: 0">{{ name }}</h4>
      </span>
    </div>
    <!-- Resize Handle -->
    <div v-if="active && !isMobile" class="sidebar-resizer" @mousedown="startResize" @touchstart="startResize" >
      <div class="resizer-handle"></div>
    </div>
    <Teleport to="body">
      <div v-if="isResizing" class="sidebar-is-resizing"></div>
    </Teleport>
  </nav>
</template>

<script>
import { globalVars } from "@/utils/constants.ts";
import { getters, mutations, state } from "@/store/index.ts";
import { installAvailable, promptInstall } from "@/utils/pwaInstall.js";
import SidebarGeneral from "./General.vue";
import SidebarSettings from "./Settings.vue";

export default {
  name: "sidebar",
  components: {
    SidebarGeneral,
    SidebarSettings,
  },
  data() {
    return {
      resizeStartX: 0,
      resizeStartWidth: 0,
      resizeBaseFontSize: 16,
      resizePendingWidth: 0,
      resizeFrame: 0,
      previousSidebarSize: null, // Remember the previous width when switching from desktop to mobile.
      pwaInstallDismissed: localStorage.getItem("pwaInstallDismissed") === "true",
    };
  },
  mounted() {
    // Ensure the sidebar is initialized correctly
    mutations.setSeenUpdate(localStorage.getItem("seenUpdate"));
    // Add keyboard event listener for Ctrl+B to toggle sidebar
    document.addEventListener('keydown', this.handleKeydown);
    document.addEventListener('mousemove', this.handleResize);
    document.addEventListener('touchmove', this.handleResize, { passive: true });
    document.addEventListener('mouseup', this.stopResize);
    document.addEventListener('touchend', this.stopResize);
  },
  beforeUnmount() {
    cancelAnimationFrame(this.resizeFrame);
    if (state.sidebar.isResizing) {
      document.documentElement.style.setProperty("--sidebar-width", `${state.sidebar.width}em`);
      mutations.setSidebarResizing(false);
      document.body.classList.remove('sidebar-resizing');
    }
    document.removeEventListener('keydown', this.handleKeydown);
    document.removeEventListener('mousemove', this.handleResize);
    document.removeEventListener('touchmove', this.handleResize);
    document.removeEventListener('mouseup', this.stopResize);
    document.removeEventListener('touchend', this.stopResize);
  },
   watch: {
    isMobile: {
      handler(newIsMobile, oldIsMobile) {
        if (newIsMobile !== oldIsMobile) {
          this.handleMobileStateChange(newIsMobile);
        }
      },
      immediate: true,
     },
   },
  computed: {
    externalLinks: () => globalVars.externalLinks,
    name: () => globalVars.name,
    releaseUrl: () => globalVars.updateAvailable,
    isSettings: () => getters.isSettings(),
    isMobile: () => getters.isMobile(),
    active: () => getters.isSidebarVisible(),
    behindOverlay: () => state.isSearchActive || (state.prompts && state.prompts.length > 0),
    sidebarWidth: () => getters.sidebarWidth(),
    isResizing: () => state.sidebar.isResizing,
    shouldShow() {
      return (
        globalVars.updateAvailable !== "" &&
        state.user.permissions.admin &&
        state.seenUpdate !== globalVars.updateAvailable &&
        !state.user.disableUpdateNotifications
      );
    },
    showPwaInstall() {
      return installAvailable.value && !this.pwaInstallDismissed && !this.isSettings && !globalVars.disablePWAInstall;
    },
  },
  methods: {
    handleKeydown(event) {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'b') {
        event.preventDefault();
        const sidebarVisible = getters.isSidebarVisible();
        const isSticky = getters.isStickySidebar();
        if (!sidebarVisible) {
          void mutations.updateCurrentUser({ stickySidebar: true });
          mutations.toggleSidebar();
        } else if (isSticky) {
          void mutations.updateCurrentUser({ stickySidebar: false });
        } else {
          mutations.toggleSidebar();
        }
      }
    },
    getBaseFontSize() {
      const rootFontSize = getComputedStyle(document.documentElement).fontSize;
      return Number.parseFloat(rootFontSize);
    },
    handleMobileStateChange(isMobile) {
      if (isMobile) {
        // If we switch to mobile, save current width and reset to default
        if (!this.previousSidebarSize) {
          this.previousSidebarSize = state.sidebar.width;
        }
        mutations.setSidebarWidth(20); // 20 em
      } else if (this.previousSidebarSize) {
        // When switching to desktop, restore previous width
        mutations.setSidebarWidth(this.previousSidebarSize);
        this.previousSidebarSize = null;
      }
    },
    startResize(event) {
      event.preventDefault();
      event.stopPropagation();
      // Handle mouse and touch events (maybe someone will want to resize in a big tablet)
      const clientX = event.clientX || (event.touches?.[0].clientX);
      this.resizeStartX = clientX;
      this.resizeStartWidth = this.sidebarWidth;
      this.resizePendingWidth = this.sidebarWidth;
      this.resizeBaseFontSize = this.getBaseFontSize();
      mutations.setSidebarResizing(true);
      document.body.classList.add('sidebar-resizing');
    },
    handleResize(event) {
      if (!state.sidebar.isResizing) return;
      event.preventDefault();
      // Same here
      const clientX = event.clientX || (event.touches?.[0].clientX);
      if (!clientX) return;
      const deltaEm = (clientX - this.resizeStartX) / this.resizeBaseFontSize;
      const newWidth = this.resizeStartWidth + deltaEm;
      this.resizePendingWidth = Math.max(state.sidebar.minWidth, Math.min(newWidth, state.sidebar.maxWidth));
      if (!this.resizeFrame) {
        this.resizeFrame = requestAnimationFrame(this.applyResizeWidth);
      }
    },
    // Only the CSS variable moves during the drag, so no component re-renders per mouse move.
    applyResizeWidth() {
      this.resizeFrame = 0;
      document.documentElement.style.setProperty("--sidebar-width", `${this.resizePendingWidth}em`);
    },
    stopResize() {
      if (!state.sidebar.isResizing) return;
      cancelAnimationFrame(this.resizeFrame);
      this.applyResizeWidth();
      mutations.setSidebarWidth(this.resizePendingWidth);
      mutations.setSidebarResizing(false);
      mutations.persistSidebarWidth();
      document.body.classList.remove('sidebar-resizing');
    },
    // Show the help overlay
    help() {
      mutations.showPrompt("help");
    },
    setSeenUpdate() {
      mutations.setSeenUpdate(globalVars.updateAvailable);
    },
    async installPwa() {
      const accepted = await promptInstall();
      if (accepted) {
        this.dismissPwaInstall();
      }
    },
    dismissPwaInstall() {
      this.pwaInstallDismissed = true;
      localStorage.setItem("pwaInstallDismissed", "true");
    },
  },
};
</script>

<style>
#sidebar {
  display: flex;
  flex-direction: column;
  padding: 1em;
  width: 20em;
  position: fixed;
  left: 0;
  z-index: 4;
  transform: translateZ(0);
  height: 100%;
  /* `translate` slides on the compositor; animating `left`/`width` re-lays out every frame. */
  transition: translate 0.22s cubic-bezier(0.2, 0, 0, 1), z-index 0s linear 0.11s;
  top: var(--header-height);
  padding-bottom: 4em;
  background-color: var(--panel-bg);
  backdrop-filter: var(--panel-blur);
  will-change: translate;
  backface-visibility: hidden;
  isolation: isolate;
}

#sidebar.behind-overlay {
  z-index: 3;
  transition: translate 0.22s cubic-bezier(0.2, 0, 0, 1), z-index 0s;
}

#sidebar.sticky {
  z-index: 3;
}

body.rtl nav {
  transform: translateX(100%);
}

#sidebar.active {
  transform: translateZ(0);
}

#sidebar.rtl nav.active {
  left: unset;
  right: 0;
}

#sidebar .button {
  width: var(--button-width, 100%);
  text-overflow: ellipsis;
}

body.rtl .action {
  direction: rtl;
  text-align: right;
}

.sidebar-is-resizing {
  position: fixed;
  inset: 0;
  z-index: 10000;
  cursor: col-resize;
}

body.sidebar-resizing :is(#main, #status-bar, #shelf, .progress-line, .nav-button) {
  transition: none !important;
}

#sidebar .action > * {
  vertical-align: middle;
}

.credits {
  font-size: 1em;
  color: var(--textPrimary);
  padding-left: 1em;
  padding-bottom: 1em;
}

.credits > span {
  display: block;
  margin-top: 0.5em;
  margin-left: 0;
}

.buffer {
  flex-grow: 1;
}

.release-banner {
  background-color: var(--primaryColor);
  display: flex !important;
  height: fit-content !important;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 1em;
}

#sidebar.scrollable {
  overflow: auto;
  scrollbar-width: none; /* Firefox */
}

#sidebar.scrollable::-webkit-scrollbar {
  display: none; /* Chrome, Safari, and Opera */
}

.sidebar-resizer {
  position: absolute;
  top: 0;
  right: -0.3em;
  width: 0.5em;
  height: 100%;
  cursor: col-resize;
  z-index: 1000;
}

.resizer-handle {
  position: absolute;
  top: 44%;
  right: 0;
  width: 0.125em;
  height: 2.5em;
}

body.sidebar-resizing .resizer-handle,
.sidebar-resizer:hover .resizer-handle {
  background-color: var(--primaryColor);
  border-radius: var(--borderRadius);
  width: 0.3em;
}
</style>
