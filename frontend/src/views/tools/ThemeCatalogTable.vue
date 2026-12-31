<template>
  <SettingsTable
    row-clickable
    item-key="id"
    :columns="columns"
    :items="draft.catalog"
    :aria-label="t('general.theme')"
    :add-aria-label="draft.quota.canCreate && !draft.busy ? t('tools.themeStudio.newTheme') : undefined"
    @add="emit('add')"
    @row-click="onRowClick"
  >
    <template #add-label>{{ t("tools.themeStudio.newTheme") }}</template>
    <template #cell-name="{ row }">
      <span class="theme-name" :aria-current="row.id === selectedId">{{ row.name }}</span>
      <span class="compact-meta small">{{ getHumanReadableFilesize(row.rawBytes) }} · {{ modified(row) }}</span>
    </template>
    <template #cell-scope="{ row }">
      <span :class="scopeBadgeClass(row)">{{ scopeLabel(row) }}</span>
    </template>
    <template #cell-size="{ row }">{{ getHumanReadableFilesize(row.rawBytes) }}</template>
    <template #cell-modified="{ row }">{{ modified(row) }}</template>
    <template #cell-actions="{ row }">
      <div class="row-actions" @click.stop @keydown.stop>
        <button
          type="button" class="action" :disabled="draft.busy"
          :aria-label="t('tools.themeStudio.editTheme', { name: row.name })"
          @mouseenter="tipEnter($event, t('general.edit'))"
          @mouseleave="tipLeave"
          @click="openEdit(row)"
        ><i class="material-symbols" aria-hidden="true">edit</i></button>
      </div>
    </template>
  </SettingsTable>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "@/i18n/index.ts";
import { mutations } from "@/store/index.ts";
import SettingsTable from "@/components/ui/Table.vue";
import type { ThemeListItem } from "@/types/themes.ts";
import { getHumanReadableFilesize } from "@/utils/files/files.ts";
import {
  hideInteractiveTooltip,
  onTooltipHelpMouseEnter,
  onTooltipHelpMouseLeave,
} from "@/utils/ui/tooltipHelp.ts";
import type { ThemeDraft } from "@/composables/tools/theme/useThemeDraft.ts";

const props = defineProps<{
  draft: ThemeDraft;
  selectedId?: string;
  promptId?: number;
  rowAction?: "select" | "open";
}>();
const emit = defineEmits<{
  add: [];
  open: [row: ThemeListItem];
  choose: [id: string];
}>();
function tipEnter(event: MouseEvent, content: string): void {
  onTooltipHelpMouseEnter(event, content);
}
function tipLeave(): void {
  onTooltipHelpMouseLeave();
}

const { t } = useI18n();
const rowAction = computed(() => props.rowAction ?? "select");
const columns = computed(() => [
  { key: "name", label: t("general.name") },
  { key: "scope", label: t("general.type") },
  { key: "size", label: t("general.size") },
  { key: "modified", label: t("files.lastModified") },
  { key: "actions", label: t("general.actions"), narrow: true, align: "right" },
]);
const scopeLabel = (row: ThemeListItem) => row.scope === "system" ? t("tools.themeStudio.system") : t("general.user");
const scopeBadgeClass = (row: ThemeListItem) => [
  "theme-scope-badge",
  "border-radius",
  row.scope === "system" ? "theme-scope-badge--system" : "theme-scope-badge--user",
];
const modified = (row: ThemeListItem) => new Date(row.updatedAt * 1000).toLocaleDateString();

function onRowClick(row: ThemeListItem) {
  if (rowAction.value === "open") emit("open", row);
  else emit("choose", row.id);
}

function openEdit(theme: ThemeListItem) {
  hideInteractiveTooltip(true);
  mutations.showPrompt({
    name: "ThemeEditPrompt",
    parentId: props.promptId,
    props: {
      title: theme.name,
      draft: props.draft,
      theme,
      optionsId: props.promptId,
    },
  });
}
</script>

<style scoped>
.theme-catalog {
  container-type: inline-size;
}

.row-actions {
  display: flex;
  justify-content: flex-end;
  gap: 0.25rem;
}

.theme-name {
  overflow-wrap: anywhere;
}

.theme-name[aria-current="true"] {
  font-weight: 600;
}

.compact-meta {
  display: none;
}

:deep(.settings-table__add) {
  gap: 0.35em;
}

:deep(tr:has(.theme-name[aria-current="true"])) {
  background: var(--surfaceSecondary);
}

.theme-scope-badge {
  display: inline-block;
  padding: 0.15rem 0.5rem;
  font-size: 0.85em;
  font-weight: 600;
  white-space: nowrap;
}

.theme-scope-badge--system {
  background: rgb(80 80 80 / 16%);
  color: #9e9e9e;
}

.theme-scope-badge--user {
  background: rgb(33 150 243 / 18%);
  color: #64b5f6;
}

@container (max-width: 32rem) {
  .settings-table-wrapper :deep(tr > :nth-child(n+2):nth-child(-n+4)) { display: none; }
  .compact-meta { display: block; }
  .row-actions .action { width: 2.25rem; }
}
</style>
