import { createApp } from "vue";
import i18n from "@/i18n/index.ts";
import { state, getters } from "@/store/index.ts";
// biome-ignore lint/correctness/noUnresolvedImports: disabled temporarily
import App from "./App.vue";
import { router } from "./router/index.ts";

import "./css/styles.css";
import { initPwaInstall } from "@/utils/browser/pwaInstall.js";
import { defaultDarkMode, syncDocumentTheme, watchSystemTheme } from "@/utils/ui/theme.js";
import { initViewportLayoutListener } from "@/utils/browser/viewport.js";

initPwaInstall();
initViewportLayoutListener();
syncDocumentTheme(defaultDarkMode());
// Live-update the theme when the OS switches appearance while in "auto" mode.
watchSystemTheme((systemDark: boolean) => {
  // The store is reactive, so updating this snapshot re-renders everything bound
  // to isDarkMode (sidebar toggle icon, active highlight) as well as the document.
  state.systemDark = systemDark;
  syncDocumentTheme(getters.isDarkMode());
});

const app = createApp(App);

// Install additionals
app.use(i18n);
app.use(router);

// Provide state to the entire application
app.provide("state", state);

// provide v-focus for components
app.directive("focus", {
  mounted: (el) => {
    // A longer timeout is sometimes needed to win a "focus race"
    // against other parts of the app that might be managing focus.
    setTimeout(() => {
      el.focus();
    }, 100);
  },
});

if (import.meta.env.DEV) {
  app.mixin({
    mounted() {
      if (this.$el?.nodeType === 1) {
        this.$el.__vue__ = this;
      }
    },
  });
}

void router.isReady().then(() => app.mount("#app"));
