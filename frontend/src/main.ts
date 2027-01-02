import { createApp } from "vue";
// biome-ignore lint/correctness/noUnresolvedImports: false positive on .vue default exports
import App from "./App.vue";
import { router } from "./router/index.ts";
import i18n from "@/i18n/index.ts";
import { getters, state } from "@/store/index.ts";
import { initPwaInstall } from "@/utils/browser/pwaInstall.ts";
import { initViewportLayoutListener } from "@/utils/browser/viewport.ts";
import { defaultDarkMode, syncDocumentTheme, watchSystemTheme } from "@/utils/ui/theme.ts";

import "./css/font-faces.css";
import "./css/styles.css";

initPwaInstall();
initViewportLayoutListener();
syncDocumentTheme(defaultDarkMode());
// Follows OS appearance changes when the theme is "auto"
watchSystemTheme((systemDark: boolean) => {
  state.systemDark = systemDark;
  syncDocumentTheme(getters.isDarkMode());
});

const app = createApp(App);
app.use(i18n);
app.use(router);

app.directive("focus", {
  mounted: (el: HTMLElement) => {
    // Delayed to win the focus race against other parts of the app
    setTimeout(() => {
      el.focus();
    }, 100);
  },
});

void router.isReady().then(() => app.mount("#app"));
