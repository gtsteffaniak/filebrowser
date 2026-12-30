<template>
  <div class="card-content">
    <div v-if="needsName" class="settings-items">
      <div class="item">
        <p v-if="action === 'copy'">{{ t("tools.themeStudio.copyHelp", { name: theme?.name }) }}</p>
        <p v-else-if="action === 'new'">{{ t("tools.themeStudio.createHelp") }}</p>
        <p v-else>{{ t("tools.themeStudio.copyToSystemConfirm") }}</p>
        <label for="theme-action-name">{{ action === "publish" ? t("tools.themeStudio.systemName") : t("general.name") }}</label>
        <input id="theme-action-name" v-model="name" class="input" :disabled="draft.busy" @keydown.enter.prevent="apply" />
      </div>
    </div>
    <div v-else class="warning-banner">
      <i class="material-symbols">warning</i>
      <span>{{ action === "delete" ? t("tools.themeStudio.deleteTheme", { name: theme?.name }) : t("tools.themeStudio.discard") }}</span>
    </div>
  </div>
  <div class="card-actions">
    <button type="button" class="button button--flat" :class="{ 'button--red': action === 'delete' }"
      :disabled="!canApply" @click="apply">{{ t("tools.themeStudio.apply") }}</button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "@/i18n/index.ts";
import { mutations } from "@/store/index.ts";
import type { ThemeListItem } from "@/types/themes.ts";
import type { ThemeAction, ThemeDraft } from "@/composables/tools/theme/useThemeDraft.ts";

const { draft, action, theme, optionsId, editId, promptId } = defineProps<{
  draft: ThemeDraft;
  action: Exclude<ThemeAction, "open" | "save" | "rename">;
  theme?: ThemeListItem;
  optionsId?: number;
  editId?: number;
  promptId: number;
}>();
const { t } = useI18n();
const name = ref(action === "copy" ? `${theme?.name} ${t("general.copy")}` : theme?.name || "");
const needsName = action !== "delete" && action !== "discard";
const canApply = computed(() => !draft.busy && (!needsName || !!name.value.trim()));

async function apply() {
  if (!canApply.value) return;
  if (!await draft.apply(action, theme?.id || "", name.value.trim())) return;
  mutations.closeTopPrompt(promptId);
  if (editId !== undefined) mutations.closeTopPrompt(editId);
  if (optionsId !== undefined) mutations.closeTopPrompt(optionsId);
}
</script>

<style scoped>
label { display: block; margin-bottom: 0.5em; }
p:first-child { margin-top: 0; }
</style>
