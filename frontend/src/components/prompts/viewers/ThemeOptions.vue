<template>
  <div class="card-content theme-options">
    <ThemeCatalogTable
      class="theme-catalog"
      :draft="draft"
      :selected-id="selectedId"
      :prompt-id="promptId"
      row-action="select"
      @choose="selectedId = $event"
      @add="showAction('new')"
    />
    <div v-if="isCurrent && draft.dirty && draft.invalid" class="warning-banner" role="alert">
      {{ t("tools.themeStudio.invalidPreview") }}
    </div>
  </div>
  <div class="card-actions">
    <button type="button" class="button button--flat" :disabled="!canApply" @click="apply">{{ t("tools.themeStudio.apply") }}</button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "@/i18n/index.ts";
import { mutations } from "@/store/index.ts";
import ThemeCatalogTable from "@/components/tools/theme/ThemeCatalogTable.vue";
import type { ThemeListItem } from "@/types/themes.ts";
import type { ThemeAction, ThemeDraft } from "@/composables/tools/theme/useThemeDraft.ts";

const { draft, promptId } = defineProps<{ draft: ThemeDraft; promptId: number }>();
const { t } = useI18n();
const selectedId = ref(draft.openTheme?.id || "");
const isCurrent = computed(() => !!selectedId.value && selectedId.value === draft.openTheme?.id);
const saving = computed(() => isCurrent.value && !draft.readOnly);
const canApply = computed(() => {
  if (draft.busy || !selectedId.value) return false;
  if (!saving.value) return !isCurrent.value;
  return draft.dirty && !draft.invalid && draft.sourceBytes <= 122880;
});

function showAction(action: Exclude<ThemeAction, "open" | "save" | "rename">, theme?: ThemeListItem) {
  const titles = {
    new: t("tools.themeStudio.newTheme"),
    copy: t("tools.themeStudio.copyTheme", { name: theme?.name }),
    delete: t("tools.themeStudio.removeTheme", { name: theme?.name }),
    publish: t("tools.themeStudio.copyToSystem"),
    discard: t("tools.themeStudio.discardAction"),
  };
  mutations.showPrompt({
    name: "ThemeActionPrompt",
    parentId: promptId,
    props: { title: titles[action], draft, action, theme, optionsId: promptId },
  });
}

async function apply() {
  if (!canApply.value) return;
  const theme = draft.catalog.find(row => row.id === selectedId.value);
  const name = saving.value ? (draft.openTheme?.name ?? theme?.name ?? "") : (theme?.name ?? "");
  if (await draft.apply(saving.value ? "save" : "open", selectedId.value, name)) {
    mutations.closeTopPrompt(promptId);
  }
}
</script>

<style scoped>
.theme-options { container-type: inline-size; }
</style>