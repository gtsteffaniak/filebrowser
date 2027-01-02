<template>
  <div class="theme-recovery">
    <h1>{{ t("tools.themeStudio.name") }}</h1>
    <p>{{ t("tools.themeStudio.recoveryHelp") }}</p>
    <button type="button" class="button" @click="reset">{{ t("general.reset") }}</button>
    <p v-if="message">{{ message }}</p>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from "vue";
import { useI18n } from "@/i18n/index.ts";
import { resetTheme } from "@/api/themes.ts";
import { formatHttpError } from "@/api/utils.ts";
import { mutations } from "@/store/index.ts";
import { applyUserThemeCSS } from "@/utils/ui/theme.ts";

const { t } = useI18n();
const message = ref("");

onMounted(() => {
  applyUserThemeCSS("");
});

async function reset() {
  message.value = "";
  try {
    const payload = await resetTheme();
    // payload.css is not applied here: this page stays unstyled, and leaving it syncs the theme
    mutations.setSavedCustomTheme(payload.selection);
    await mutations.syncAppliedTheme();
    message.value = t("settings.settingsUpdated");
  } catch (e) {
    message.value = formatHttpError(e);
  }
}
</script>

<style scoped>
.theme-recovery {
  max-width: 32rem;
  margin: 4rem auto;
  padding: 1.5rem;
  font-family: sans-serif;
}
</style>
