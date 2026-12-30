<template>
  <div class="card-content theme-edit info-content">
    <div class="info-grid">
      <div class="info-section">
        <div class="info-item info-item--name">
          <strong>{{ t("general.name") }}</strong>
          <div class="info-item-value">
            <div v-if="!editingName || readOnly" class="name-value">
              <span class="name-text">{{ name }}</span>
              <button
                v-if="!readOnly"
                type="button" class="action name-edit"
                :aria-label="t('general.edit')"
                :disabled="draft.busy"
                @mouseenter="tipEnter($event, t('general.edit'))"
                @mouseleave="tipLeave"
                @click="startRename"
              ><i class="material-symbols" aria-hidden="true">edit</i></button>
            </div>
            <div v-else class="form-flex-group name-form">
              <input
                id="theme-edit-name"
                ref="nameInput"
                v-model="name"
                class="input form-form flat-right form-grow"
                :disabled="draft.busy"
                @keydown.enter.prevent="rename"
                @keydown.escape.stop.prevent="cancelRename"
              />
              <button
                type="button" class="button form-button flat-left name-save"
                :disabled="!canRename"
                :aria-label="t('tools.themeStudio.renameTheme')"
                @mouseenter="tipEnter($event, t('tools.themeStudio.renameTheme'))"
                @mouseleave="tipLeave"
                @click="rename"
              ><i class="material-symbols" aria-hidden="true">save</i></button>
            </div>
          </div>
        </div>
        <div class="info-item">
          <strong>{{ t("general.type") }}</strong>
          <span><span :class="scopeBadgeClass">{{ scopeLabel }}</span></span>
        </div>
        <div class="info-item">
          <strong>{{ t("general.size") }}</strong>
          <span>{{ getHumanReadableFilesize(theme.rawBytes) }}</span>
        </div>
        <div class="info-item">
          <strong>{{ t("files.lastModified") }}</strong>
          <span>{{ modified }}</span>
        </div>
      </div>
    </div>
    <div class="action-list">
      <button
        type="button" class="action" :disabled="draft.busy"
        :aria-label="t('tools.themeStudio.openInEditor')"
        @mouseenter="tipEnter($event, t('tools.themeStudio.openInEditor'))"
        @mouseleave="tipLeave"
        @click="openInEditor"
      ><i class="material-symbols" aria-hidden="true">edit_note</i></button>
      <button
        type="button" class="action" :disabled="draft.busy || !draft.quota.canCreate"
        :aria-label="t('tools.themeStudio.createCopy')"
        @mouseenter="tipEnter($event, t('tools.themeStudio.createCopy'))"
        @mouseleave="tipLeave"
        @click="showAction('copy')"
      ><i class="material-symbols" aria-hidden="true">content_copy</i></button>
      <button
        v-if="canDelete" type="button" class="action action--danger" :disabled="draft.busy"
        :aria-label="t('general.delete')"
        @mouseenter="tipEnter($event, t('general.delete'))"
        @mouseleave="tipLeave"
        @click="showAction('delete')"
      ><i class="material-symbols" aria-hidden="true">delete</i></button>
      <button
        v-if="canPublish" type="button" class="action"
        :disabled="draft.busy || (draft.dirty && draft.openTheme?.id === theme.id)"
        :aria-label="t('tools.themeStudio.copyToSystem')"
        @mouseenter="tipEnter($event, t('tools.themeStudio.copyToSystem'))"
        @mouseleave="tipLeave"
        @click="showAction('publish')"
      ><i class="material-symbols" aria-hidden="true">publish</i></button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef } from "vue";
import { useI18n } from "@/i18n/index.ts";
import { getters, mutations } from "@/store/index.ts";
import type { ThemeListItem } from "@/types/themes.ts";
import { getHumanReadableFilesize } from "@/utils/files/files.ts";
import {
  hideInteractiveTooltip,
  onTooltipHelpMouseEnter,
  onTooltipHelpMouseLeave,
} from "@/utils/ui/tooltipHelp.ts";
import type { ThemeAction, ThemeDraft } from "@/composables/tools/theme/useThemeDraft.ts";

const { draft, theme, optionsId, promptId } = defineProps<{
  draft: ThemeDraft;
  theme: ThemeListItem;
  optionsId?: number;
  promptId: number;
}>();
function tipEnter(event: MouseEvent, content: string): void {
  onTooltipHelpMouseEnter(event, content);
}
function tipLeave(): void {
  onTooltipHelpMouseLeave();
}

const { t } = useI18n();
const name = ref(theme.name);
const savedName = ref(theme.name);
const editingName = ref(false);
const nameInput = useTemplateRef<HTMLInputElement>("nameInput");
const readOnly = computed(() => theme.bundled || (theme.scope === "system" && !getters.isAdmin()));
const scopeLabel = computed(() => theme.scope === "system" ? t("tools.themeStudio.system") : t("general.user"));
const scopeBadgeClass = computed(() => [
  "theme-scope-badge",
  "border-radius",
  theme.scope === "system" ? "theme-scope-badge--system" : "theme-scope-badge--user",
]);
const modified = computed(() => new Date(theme.updatedAt * 1000).toLocaleDateString());
const trimName = computed(() => name.value.trim());
const nameChanged = computed(() => trimName.value && trimName.value !== savedName.value);
const canRename = computed(() => !readOnly.value && !draft.busy && nameChanged.value);
const canDelete = computed(() => !readOnly.value);
const canPublish = computed(() => getters.isAdmin() && theme.scope === "private");

async function startRename() {
  hideInteractiveTooltip(true);
  editingName.value = true;
  await nextTick();
  nameInput.value?.focus();
  nameInput.value?.select();
}

function cancelRename() {
  name.value = savedName.value;
  editingName.value = false;
}

function showAction(action: Exclude<ThemeAction, "open" | "save" | "rename">) {
  hideInteractiveTooltip(true);
  const titles = {
    copy: t("tools.themeStudio.copyTheme", { name: theme.name }),
    delete: t("tools.themeStudio.removeTheme", { name: theme.name }),
    publish: t("tools.themeStudio.copyToSystem"),
    new: t("tools.themeStudio.newTheme"),
    discard: t("tools.themeStudio.discardAction"),
  };
  mutations.showPrompt({
    name: "ThemeActionPrompt",
    parentId: promptId,
    props: {
      title: titles[action],
      draft,
      action,
      theme,
      optionsId,
      editId: promptId,
    },
  });
}

async function openInEditor() {
  hideInteractiveTooltip(true);
  if (await draft.apply("open", theme.id, theme.name)) {
    mutations.closeTopPrompt(promptId);
    if (optionsId !== undefined) mutations.closeTopPrompt(optionsId);
  }
}

async function rename() {
  if (!canRename.value) return;
  hideInteractiveTooltip(true);
  if (await draft.apply("rename", theme.id, trimName.value)) {
    savedName.value = trimName.value;
    name.value = trimName.value;
    editingName.value = false;
  }
}
</script>

<style scoped src="@/css/components/InfoGrid.css"></style>
<style scoped>
.info-grid {
  gap: 0.5em;
  margin-bottom: 0.5em;
}
.info-section {
  gap: 0.25em;
}
.info-item--name {
  align-items: center;
}
.info-item-value {
  flex: 1;
  min-width: 0;
  color: var(--textSecondary);
}
.name-value {
  display: flex;
  align-items: center;
  gap: 0.35em;
  width: 100%;
  min-height: 2em;
}
.name-text {
  flex: 1;
  min-width: 0;
  overflow-wrap: anywhere;
  line-height: 1.35;
}
.name-form {
  width: 100%;
  align-items: stretch;
}
.name-form.form-flex-group > .form-grow {
  min-width: 0;
}
.name-save {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 2.5em;
  padding-inline: 0.65em;
}
.name-save i {
  font-size: 1.25em;
}
.name-edit {
  flex-shrink: 0;
}
.action-list {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.25rem;
  margin-top: 1.25em;
}
.action-list .action {
  width: 2.5rem;
  height: 2.5rem;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}
.action--danger:not(:disabled) { color: var(--red, #c62828); }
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
</style>