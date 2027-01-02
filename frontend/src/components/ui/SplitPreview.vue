<template>
  <div
    v-if="active"
    class="split-divider"
    :class="{ resizing }"
    role="separator"
    aria-orientation="vertical"
    :aria-label="t('editor.splitView')"
    :aria-valuenow="Math.round(100 - previewPercent)"
    aria-valuemin="20"
    aria-valuemax="80"
    tabindex="0"
    @pointerdown.prevent="startResize"
    @pointermove="resize"
    @lostpointercapture="resizing = false"
    @keydown.left.prevent="update(previewPercent + 2)"
    @keydown.right.prevent="update(previewPercent - 2)"
  ></div>
  <div v-show="visible" class="split-preview-pane" :style="{ flexBasis: active ? `${previewPercent}%` : '100%' }">
    <slot name="toolbar" />
    <Scrollbar ref="scrollbar" force-enabled class="split-preview-scrollbar">
      <slot />
    </Scrollbar>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from "@/i18n/index.ts";
import { ref, useTemplateRef } from "vue";
import type { VNode } from "vue";
import Scrollbar from "@/components/ui/Scrollbar.vue";

const props = defineProps<{
  active: boolean;
  visible: boolean;
  resizeContainer: HTMLElement | null;
  previewPercent: number;
}>();
const emit = defineEmits<{ resize: [percent: number] }>();
defineSlots<{ default?: () => VNode[]; toolbar?: () => VNode[] }>();
const { t } = useI18n();
const scrollbar = useTemplateRef<InstanceType<typeof Scrollbar>>("scrollbar");
const resizing = ref(false);
defineExpose({ scrollElement: () => scrollbar.value?.$el as HTMLElement | undefined });

function update(percent: number) {
  emit("resize", Math.min(80, Math.max(20, percent)));
}

function startResize(event: PointerEvent) {
  if (event.button !== 0 || !event.isPrimary) return;
  const divider = event.currentTarget as HTMLElement;
  divider.setPointerCapture(event.pointerId);
  resizing.value = true;
}

function resize(event: PointerEvent) {
  if (!resizing.value || !event.isPrimary) return;
  const rect = props.resizeContainer?.getBoundingClientRect();
  if (rect?.width) update(((rect.right - event.clientX) / rect.width) * 100);
}
</script>

<style scoped>
.split-divider {
  flex: 0 0 5px;
  position: relative;
  cursor: col-resize;
  touch-action: none;
  user-select: none;
  background-color: transparent;
}

.split-divider::before {
  content: "";
  position: absolute;
  left: 2px;
  top: 0;
  bottom: 0;
  width: 1px;
  background-color: var(--alt-background);
}

.split-divider:focus-visible::before,
.split-divider:hover::before,
.split-divider.resizing::before {
  background-color: var(--primaryColor);
}

.split-preview-pane {
  display: flex;
  flex-direction: column;
  flex: 0 0 auto;
  min-width: 0;
  height: 100%;
  position: relative;
  overflow: hidden;
}

.split-preview-scrollbar {
  flex: 1;
  min-height: 0;
  width: 100%;
  overflow-y: auto;
  scrollbar-width: none;
}

.split-preview-scrollbar::-webkit-scrollbar {
  display: none;
  width: 0;
}
</style>
