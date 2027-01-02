<template>
  <SplitPreview
    v-if="active"
    ref="preview"
    :active="active"
    visible
    :preview-percent="previewPercent"
    :resize-container="resizeContainer"
    @resize="setPreviewPercent"
  >
    <MarkdownViewer
      :split-mode="true"
      :live-content="liveMarkdownContent"
      :scroll-target="previewScrollEl"
    />
  </SplitPreview>
  <FloatingActionButton
    v-if="showSplitViewToggle"
    icon="vertical_split"
    :label="splitViewActionLabel"
    @press="toggleSplitView"
  />
</template>

<script lang="ts">
import type { PropType } from "vue";
import type { Ace } from "ace-builds";
import i18n from "@/i18n/index.ts";
import { state, getters, mutations } from "@/store/index.ts";
import { createAsyncComponent } from "@/utils/browser/asyncComponent.ts";
import SplitPreview from "@/components/ui/SplitPreview.vue";
import FloatingActionButton from "@/components/ui/controls/FloatingActionButton.vue";
import { createScrollSyncGuard } from "@/utils/preview/markdownScrollSync.ts";

const MD_SPLIT_PERCENT_KEY = "mdSplitPercent";
const LIVE_CONTENT_INTERVAL_MS = 185; // Throttle preview updates to avoid performance issues

function loadPreviewPercent() {
  const stored = Number(sessionStorage.getItem(MD_SPLIT_PERCENT_KEY));
  return stored >= 20 && stored <= 80 ? stored : 50;
}

export default {
  name: "markdownSplitView",
  components: {
    SplitPreview,
    FloatingActionButton,
    MarkdownViewer: createAsyncComponent(() => import("@/views/files/MarkdownViewer.vue")),
  },
  props: {
    editor: {
      type: Object as PropType<Ace.Editor | null>,
      default: null,
    },
    active: {
      type: Boolean,
      default: false,
    },
    resizeContainer: {
      type: Object as PropType<HTMLElement | null>,
      default: null,
    },
  },
  emits: {
    resize: (percent: number) => typeof percent === "number",
  },
  data: () => ({
    liveMarkdownContent: "", // editor current buffer
    liveContentTimer: null as ReturnType<typeof setTimeout> | null,
    liveContentLastFlush: 0, // the last flush, for throttling
    previewScrollEl: null as HTMLElement | null, // DOM node MarkdownViewer should scroll in split mode
    scrollGuard: createScrollSyncGuard(),
    lastEditAt: 0, // used to ignore incoming scroll for a bit while typing
    previewPercent: loadPreviewPercent(), // width of this pane, dragged via the divider; persisted across the session
  }),
  watch: {
    editor(editor: Ace.Editor | null) {
      if (this.active) {
        this.liveMarkdownContent = editor?.getValue() || "";
      }
    },
    async active(isActive: boolean) {
      if (isActive) {
        this.$emit("resize", 100 - this.previewPercent);
        this.liveMarkdownContent = this.editor?.getValue() || "";
      }
      await this.$nextTick();
      this.previewScrollEl = isActive ? (this.previewScrollWrapperEl() || null) : null;
    },
  },
  async mounted() {
    if (this.active) {
      this.$emit("resize", 100 - this.previewPercent);
      this.liveMarkdownContent = this.editor?.getValue() || "";
      await this.$nextTick();
      this.previewScrollEl = this.previewScrollWrapperEl() || null;
    }
  },
  beforeUnmount() {
    if (this.scrollGuard.cancel()) {
      this.syncScrollRatio();
    }
    if (this.liveContentTimer) {
      clearTimeout(this.liveContentTimer);
      this.liveContentTimer = null;
    }
  },
  computed: {
    showSplitViewToggle() {
      return getters.showSplitViewToggle();
    },
    splitViewActionLabel() {
      return getters.isSplitViewActive() ? i18n.global.t("editor.exitSplitView") : i18n.global.t("editor.splitView");
    },
  },
  methods: {
    toggleSplitView() {
      const isExiting = state.editor.markdownSplitView;
      if (isExiting && state.editor.dirty && !this.exitSplitViewStaysInEditor()) {
        this.showSaveBeforeExitPrompt(() => mutations.toggleSplitView());
        return;
      }
      mutations.toggleSplitView();
    },
    exitSplitViewStaysInEditor() {
      const hash = window.location.hash;
      switch (hash) {
        case '#edit': return true;
        case '#preview': return false;
      }
      return !!state.user.preferEditorForMarkdown;
    },
    showSaveBeforeExitPrompt(onConfirmAction: { (): void; (): void; }) {
      mutations.showPrompt({
        name: "SaveBeforeExit",
        pinned: true,
        confirm: async () => {
          try {
            if (state.editor.saveHandler) {
              await state.editor.saveHandler();
            }
          } catch (_e) {
            return;
          }
          mutations.setEditorDirty(false);
          onConfirmAction();
        },
        discard: () => {
          mutations.setEditorDirty(false);
          onConfirmAction();
        },
        cancel: () => {
          // do nothing
        },
      });
    },
    previewScrollWrapperEl(): HTMLElement | undefined {
      return (this.$refs.preview as InstanceType<typeof SplitPreview> | undefined)?.scrollElement();
    },
    setPreviewPercent(percent: number) {
      this.previewPercent = percent;
      sessionStorage.setItem(MD_SPLIT_PERCENT_KEY, String(percent));
      this.$emit("resize", 100 - percent);
    },
    setLiveContent(value: string) {
      this.liveMarkdownContent = value;
    },
    handleEditorChange() {
      this.lastEditAt = Date.now();
      if (this.active) {
        this.scheduleLiveContentUpdate();
      }
    },
    // Batches preview updates without re-parsing markdown on every single keystroke.
    scheduleLiveContentUpdate() {
      if (this.liveContentTimer) return;
      const elapsed = Date.now() - this.liveContentLastFlush;
      const delay = elapsed >= LIVE_CONTENT_INTERVAL_MS ? 0 : LIVE_CONTENT_INTERVAL_MS - elapsed;
      this.liveContentTimer = setTimeout(() => {
        this.liveContentTimer = null;
        this.liveContentLastFlush = Date.now();
        if (this.editor) {
          this.liveMarkdownContent = this.editor.getValue();
        }
      }, delay);
    },
    syncScrollRatio() {
      if (!this.editor) return;
      const session = this.editor.session;
      const lineHeight = this.editor.renderer.lineHeight || 16;
      const screenRow = session.getScrollTop() / lineHeight;
      const { row } = session.screenToDocumentPosition(Math.floor(screenRow), 0);
      const maxRow = Math.max(0, session.getLength() - 1);
      const lastScreenRow = this.editor.renderer.getLastFullyVisibleRow();
      const { row: lastDocumentRow } = session.screenToDocumentPosition(lastScreenRow, 0);
      const atBottom = lastDocumentRow >= maxRow;
      mutations.setEditorScrollRatio(atBottom ? maxRow : row, 'editor');
    },
    // Called by the editor on every 'changeScrollTop' event
    handleEditorScroll() {
      this.scrollGuard.schedule(() => this.syncScrollRatio());
    },
    // Called by the editor when a remote scroll ratio needs to be applied. Ignored for a bit after
    // typing unless force is set (used for the initial restore on mount)
    applyScrollRatio(row: number, force = false) {
      if (!this.editor) return;
      if (!force && Date.now() - this.lastEditAt < 500) return;
      const lineHeight = this.editor.renderer.lineHeight || 16;
      const maxRow = Math.max(0, this.editor.session.getLength() - 1);
      const session = this.editor.session;
      const screenRow = session.documentToScreenPosition(Math.floor(row), 0).row;
      const target = row >= maxRow ? Number.MAX_SAFE_INTEGER : screenRow * lineHeight;
      this.scrollGuard.applyRemote(() => session.setScrollTop(target));
    },
  },
};
</script>
