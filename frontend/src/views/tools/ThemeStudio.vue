<template>
  <div ref="panes" class="theme-studio">
    <template v-if="editing">
    <div v-show="showEdit" class="editor-pane" :class="{ single: !showSplit }">
      <EditorToolbar
        :key="draft.bufferVersion"
        ref="toolbar"
        :editor="editor"
        :save-handler="saveTheme"
        :save-disabled="draft.readOnly || draft.busy || !draft.dirty || draft.invalid"
        :actions="editorActions"
      />
      <SlidingTabs class="edit-mode" v-model="editMode" :tabs="editModes" />
      <ThemeBasicPanel
        v-if="editMode === 'basic'"
        v-model:dark="dark"
        :source="draft.draftSource"
        :disabled="draft.readOnly || draft.busy"
        @preview="draft.draftSource = $event"
        @commit="commitSource"
        @keydown.ctrl.s.prevent="toolbar?.save()"
        @keydown.meta.s.prevent="toolbar?.save()"
      />
      <div v-show="editMode === 'css'" class="css-editor">
        <Editor
          viewer-mode
          hide-toolbar
          editor-mode="css"
          :read-only="draft.readOnly"
          status-bar
          @ready="setupEditor"
        />
      </div>
    </div>
    <SplitPreview
      :visible="showPreview"
      :active="showSplit"
      :resize-container="panes"
      :preview-percent="state.themeStudioSplitPercent"
      @resize="mutations.setThemeStudioSplitPercent"
    >
      <template #toolbar>
        <div class="preview-controls">
          <ExpandDropdown v-model="group" :options="groups" :aria-label="t('tools.themeStudio.components')" />
          <div class="preview-actions">
            <button v-if="canFullscreen" type="button" class="action" :aria-label="t('player.fullscreen')" :title="t('player.fullscreen')" @click="themePreview?.toggleFullscreen()">
              <i class="material-symbols">fullscreen</i>
            </button>
            <button type="button" class="action" :aria-label="t('profileSettings.darkMode')" :title="t('profileSettings.darkMode')" :aria-pressed="dark" @click="dark = !dark">
              <i class="material-symbols">{{ dark ? 'dark_mode' : 'light_mode' }}</i>
            </button>
            <button type="button" class="action" :aria-label="t('tools.themeStudio.narrow')" :title="t('tools.themeStudio.narrow')" :aria-pressed="narrow" @click="narrow = !narrow">
              <i class="material-symbols">mobile</i>
            </button>
            <button type="button" class="action" :aria-label="t('tools.themeStudio.applyPreview')" :title="t('tools.themeStudio.applyPreview')" :aria-pressed="enabled" @click="enabled = !enabled">
              <i class="material-symbols">{{ enabled ? 'visibility' : 'visibility_off' }}</i>
            </button>
          </div>
        </div>
      </template>
      <ThemePreview ref="themePreview" :css="enabled ? previewCSS : ''" :dark="dark" :narrow="narrow" :group="group" :system-theme-id="systemThemeId" />
    </SplitPreview>
    <div v-if="!optionsOpen && draft.invalid" class="warning-banner" role="alert">
      {{ t("tools.themeStudio.invalidPreview") }}
    </div>
    <FloatingActionButton
      position="top-right"
      position-mode="absolute"
      :offset="{ top: '0.5rem', right: '0.5rem' }"
      :auto-hide="false"
      :icon="nextView.icon"
      :label="nextView.label"
      @press="view = nextView.mode"
    />
    </template>
    <div v-else class="theme-studio-splash">
      <p class="splash-lead">{{ t("tools.themeStudio.splashLead") }}</p>
      <ThemeCatalogTable
        class="theme-catalog"
        :draft="draft"
        row-action="open"
        @open="openTheme"
        @add="startNewTheme"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch, useTemplateRef } from "vue";
import { onBeforeRouteLeave, onBeforeRouteUpdate } from "vue-router";
import ace, { type Ace } from "ace-builds";
import { useI18n } from "@/i18n/index.ts";
import { createAsyncComponent } from "@/utils/browser/asyncComponent.ts";
import { getters, mutations, state } from "@/store/index.ts";
import EditorToolbar from "@/components/files/editor/EditorToolbar.vue";
import ExpandDropdown from "@/components/ui/controls/ExpandDropdown.vue";
import FloatingActionButton from "@/components/ui/controls/FloatingActionButton.vue";
import SlidingTabs from "@/components/ui/controls/SlidingTabs.vue";
import SplitPreview from "@/components/ui/SplitPreview.vue";
import ThemeBasicPanel from "@/components/tools/theme/ThemeBasicPanel.vue";
import ThemeCatalogTable from "@/components/tools/theme/ThemeCatalogTable.vue";
import ThemePreview from "@/components/tools/theme/ThemePreview.vue";
import { useThemeDraft, type ThemeAction } from "@/composables/tools/theme/useThemeDraft.ts";
import type { ThemeListItem } from "@/types/themes.ts";

const Editor = createAsyncComponent(() => import("@/views/files/Editor.vue"));
const { t } = useI18n();
const draft = useThemeDraft();
const panes = useTemplateRef<HTMLElement>("panes");
const themePreview = useTemplateRef<InstanceType<typeof ThemePreview>>("themePreview");
const canFullscreen = document.fullscreenEnabled;
const editor = shallowRef<Ace.Editor>();
const toolbar = useTemplateRef<InstanceType<typeof EditorToolbar>>("toolbar");
let timer: ReturnType<typeof setTimeout> | undefined;
const previewCSS = ref("");
const view = ref<"split" | "editor" | "preview">(getters.isMobile() ? "editor" : "split");
const dark = ref(getters.isDarkMode());
const narrow = ref(getters.isMobile());
const enabled = ref(true);
const group = ref("all");
const editMode = ref("basic");
const editModes = computed(() => [
  { id: "basic", label: t("tools.themeStudio.basicMode"), icon: "tune" },
  { id: "css", label: "CSS", icon: "code" },
]);
const groups = computed(() => [
  { value: "all", label: t("tools.themeStudio.allComponents") },
  { value: "files", label: t("tools.themeStudio.files") },
  { value: "sidebar", label: t("tools.themeStudio.sidebar") },
  { value: "context", label: t("tools.themeStudio.contextMenu") },
  { value: "prompts", label: t("tools.themeStudio.prompts") },
  { value: "settings", label: t("general.settings") },
  { value: "controls", label: t("tools.themeStudio.controls") },
  { value: "activity", label: t("tools.themeStudio.activity") },
  { value: "notifications", label: t("notifications.title") },
]);
const showSplit = computed(() => !getters.isMobile() && view.value === "split");
const showEdit = computed(() => (getters.isMobile() ? view.value === "editor" : view.value !== "preview"));
const showPreview = computed(() => (getters.isMobile() ? view.value === "preview" : view.value === "split"));
const nextView = computed(() => {
  if (getters.isMobile()) {
    if (view.value === "editor") {
      return { mode: "preview", icon: "visibility", label: t("general.preview") } as const;
    }
    return { mode: "editor", icon: "edit", label: t("general.edit") } as const;
  }
  if (view.value === "split") {
    return { mode: "editor", icon: "edit", label: t("general.edit") } as const;
  }
  return { mode: "split", icon: "vertical_split", label: t("editor.splitView") } as const;
});
watch(() => getters.isMobile(), mobile => { view.value = mobile ? "editor" : "split"; });
const optionsOpen = computed(() => state.prompts.find(prompt => prompt.name === "ThemeOptions"));
const editing = computed(() => !!draft.openTheme);
const systemThemeId = computed(() => (draft.openTheme?.scope === "system" ? draft.openTheme.id : undefined));

const editorActions = computed(() => [
  { id: "theme", icon: "palette", title: t("tools.themeStudio.changeTheme"), action: openOptions, disabled: draft.busy },
  ...(editMode.value === "css"
    ? [{ id: "component", icon: "add", title: t("tools.themeStudio.addComponent"), action: openPicker, disabled: draft.busy }]
    : []),
]);

async function saveTheme() {
  const theme = draft.openTheme;
  if (!theme) return;
  commitSource(draft.draftSource);
  if (!await draft.apply("save", theme.id, theme.name)) {
    throw new Error("theme save failed");
  }
}

function commitSource(source: string) {
  if (draft.readOnly || draft.busy) return;
  const aceEditor = editor.value;
  // The editor loads lazily, and picks up the draft once ready
  if (aceEditor && aceEditor.getValue() !== source) {
    aceEditor.session.markUndoGroup();
    aceEditor.setValue(source, -1);
    aceEditor.session.markUndoGroup();
  }
  draft.draftSource = source;
}

function openPicker() {
  mutations.showPrompt({
    name: "ThemeComponentPicker",
    props: { title: t("tools.themeStudio.addComponent"), readOnly: draft.readOnly, insert: insertRule },
  });
}

function insertRule(selector: string) {
  const aceEditor = editor.value;
  if (!aceEditor || draft.readOnly || draft.busy) return;
  const session = aceEditor.session;
  const row = session.getLength() - 1;
  const column = session.getLine(row).length;
  const gap = column ? "\n\n" : row ? "\n" : "";
  session.markUndoGroup();
  const end = session.insert({ row, column }, `${gap}${selector} {\n}\n`);
  session.markUndoGroup();
  const openRow = end.row - 1;
  const openCol = session.getLine(openRow).indexOf("{") + 1;
  aceEditor.selection.setRange(new ace.Range(openRow, openCol, openRow, openCol));
  aceEditor.scrollToLine(end.row - 2, true, false, () => {});
  aceEditor.focus();
}

function openOptions() {
  if (optionsOpen.value) return;
  mutations.showPrompt({ name: "ThemeOptions", props: { title: t("tools.themeStudio.options"), draft } });
}

async function openTheme(row: ThemeListItem) {
  if (!state.previousHistoryItem?.returnTo) {
    mutations.setPreviousHistoryItem({
      name: row.name,
      source: "",
      path: "",
      returnTo: state.route.fullPath,
    });
  }
  await draft.apply("open", row.id, row.name);
}

function startNewTheme() {
  mutations.showPrompt({
    name: "ThemeActionPrompt",
    props: { title: t("tools.themeStudio.newTheme"), draft, action: "new" as const satisfies ThemeAction },
  });
}

function setupEditor(instance: Ace.Editor) {
  instance.session.setOption("useWorker", false);
  instance.renderer.setScrollMargin(0, 72, 0, 0);
  instance.commands.addCommand({
    name: "saveTheme",
    bindKey: { win: "Ctrl-S", mac: "Command-S" },
    exec: () => toolbar.value?.save(),
    readOnly: true,
  });
  instance.setValue(draft.draftSource, -1);
  instance.session.getUndoManager().reset();
  instance.on("change", () => { draft.draftSource = instance.getValue(); });
  editor.value = instance;
}

function flushPreview() {
  clearTimeout(timer);
  timer = undefined;
  if (showPreview.value && !draft.invalid) previewCSS.value = draft.draftSource;
}

watch(showPreview, flushPreview);
watch(() => draft.draftSource, () => {
  if (showPreview.value && !timer) timer = setTimeout(flushPreview, 185);
});
watch(() => draft.bufferVersion, () => {
  editor.value?.setValue(draft.draftSource, -1);
  editor.value?.session.getUndoManager().reset();
  previewCSS.value = "";
  flushPreview();
});
watch(editing, ready => {
  if (!ready) editor.value = undefined;
});
watch(() => state.themeStudio.activeThemeId, (id, previous) => {
  if (previous && !id && draft.openTheme) {
    draft.load();
  }
});

function beforeUnload(event: BeforeUnloadEvent) {
  if (draft.dirty) {
    event.preventDefault();
    event.returnValue = "";
  }
}

onBeforeRouteLeave(draft.confirmDiscard);
onBeforeRouteUpdate((to, from) => to.path === from.path || draft.confirmDiscard());
onMounted(() => {
  window.addEventListener("beforeunload", beforeUnload);
  void draft.initialize();
});

onBeforeUnmount(() => {
  const picker = state.prompts.find(prompt => prompt.name === "ThemeComponentPicker");
  if (picker) mutations.closeTopPrompt(picker.id);
  if (optionsOpen.value) {
    const child = state.prompts.find(prompt => prompt.parentId === optionsOpen.value?.id);
    if (child) mutations.closeTopPrompt(child.id);
    mutations.closeTopPrompt(optionsOpen.value.id);
  }
  window.removeEventListener("beforeunload", beforeUnload);
  clearTimeout(timer);
});
</script>

<style scoped>
.theme-studio {
  display: flex;
  position: relative;
  isolation: isolate;
  flex: 1;
  min-height: 0;
  color: var(--textPrimary);
}

.theme-studio-splash {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 1.25em 1.5em 2em;
  max-width: 56rem;
  margin: 0 auto;
  width: 100%;
  box-sizing: border-box;
}

.splash-lead {
  margin: 0 0 1.25em;
  color: var(--textSecondary);
  font-size: 1.05em;
  line-height: 1.45;
}

.editor-pane {
  display: flex;
  flex-direction: column;
  min-width: 0;
  flex: 1;
}

.editor-pane.single :deep(.editor-toolbar) { margin-right: 4.5rem; }
.edit-mode {
  margin: 0.5em 1em;
}

.css-editor {
  position: relative;
  min-height: 0;
  min-width: 0;
  flex: 1;
}

.theme-studio :deep(.split-preview-pane) {
  container-type: inline-size;
}

.preview-controls, .preview-actions {
  display: flex;
  align-items: center;
  gap: 0.35em;
}

.preview-controls {
  padding: 0.5rem 4.5rem 0.5rem 0.75rem;
  flex-wrap: wrap;
  justify-content: space-between;
  background: var(--surfacePrimary);
  border-bottom: 1px solid var(--divider);
}

.expand-dropdown {
  flex: 1 1 11em;
  max-width: 22em;
}

.preview-actions i {
  padding: 0.35em;
}

.action[aria-pressed="true"] {
  color: var(--primaryColor);
  background: var(--surfaceSecondary);
  border-radius: var(--borderRadius);
}

.warning-banner {
  position: absolute;
  bottom: 0;
  left: 1em;
  right: 1em;
  z-index: 10;
}

@container (max-width: 23em) {
  .preview-actions {
    gap: 0;
    flex-wrap: wrap;
  }
  .preview-actions i { padding: 0.25em; }
}
</style>
