<template>
  <media-slider
    ref="slider"
    data-time-slider
    class="media-slider"
    :class="isVideo ? 'media-time-slider' : 'audio-time-slider'"
    :label="seekLabel"
    :step="0.5"
    @value-change="onValueChange"
    @value-commit="onValueCommit"
    @pointermove="onPointerMove"
  >
    <media-slider-track class="media-slider-track" :class="{ 'media-time-slider-chapter-track': isVideo }">
      <media-slider-buffer class="media-slider-buffer" :class="{ 'media-time-slider-chapter-layer': isVideo }" />
      <media-slider-fill class="media-slider-fill" :class="{ 'media-time-slider-chapter-layer': isVideo }" />
    </media-slider-track>
    <media-slider-thumb class="media-slider-thumb" :class="isVideo ? 'media-time-slider-thumb' : 'audio-time-slider-thumb'" />
    <media-slider-preview class="media-slider-preview" overflow="clamp">
      <div
        v-if="timeLabel"
        :class="isVideo
          ? 'media-slider-preview-content media-time-slider-preview-content'
          : 'media-slider-preview-content media-popup-surface media-tooltip audio-time-slider-preview-content'"
      >
        <span ref="timeText" :class="isVideo ? 'media-time-slider-value' : 'audio-time-slider-value'" aria-hidden="true"></span>
      </div>
    </media-slider-preview>
  </media-slider>
</template>

<script setup lang="ts">
import "@videojs/html/ui/slider";
import "@videojs/html/ui/slider-track";
import "@videojs/html/ui/slider-buffer";
import "@videojs/html/ui/slider-fill";
import "@videojs/html/ui/slider-thumb";
import "@videojs/html/ui/slider-preview";
import type { AudioPlayerStore } from "@videojs/html";
import { computed, onBeforeUnmount, onMounted, useTemplateRef, watch } from "vue";
import { formatDuration } from "@/utils/files/files.js";

type TimeSliderStore = Pick<
  AudioPlayerStore,
  "duration" | "currentTime" | "buffered" | "paused" | "seeking" | "seek" | "subscribe" | "target"
>;

const props = withDefaults(
  defineProps<{
    store: TimeSliderStore | null;
    variant: "video" | "audio";
    timeLabel?: boolean;
  }>(),
  { timeLabel: true },
);

const isVideo = computed(() => props.variant === "video");
// Same key and text as the stock time slider
const seekLabel = { key: "slider.seek", text: "Seek" };

const slider = useTemplateRef<HTMLElementTagNameMap["media-slider"]>("slider");
const timeText = useTemplateRef<HTMLSpanElement>("timeText");

// The player store updates the time on every animation frame while playing
const PLAYING_SYNC_INTERVAL_MS = 100;

/** True from the first change of a press or key step until its commit */
let interacting = false;
let unsubscribe: (() => void) | null = null;
let lastSyncAt = 0;
let lastPaused = true;
let lastSeeking = false;
let lastDuration = 0;
let lastBufferedEnd = 0;

function showTime(seconds: number): void {
  if (timeText.value) {
    timeText.value.textContent = formatDuration(seconds) || "0:00";
  }
}

function syncFromStore(): void {
  const el = slider.value;
  const store = props.store;
  if (!el || !store) return;
  const { duration, currentTime, buffered, paused, seeking } = store;
  const bufferedEnd = buffered.at(-1)?.[1] ?? 0;
  lastSyncAt = performance.now();
  lastPaused = paused;
  lastSeeking = seeking;
  lastDuration = duration;
  lastBufferedEnd = bufferedEnd;
  const hasDuration = duration > 0;
  el.disabled = !hasDuration;
  el.max = hasDuration ? duration : 1;
  if (!interacting) {
    el.value = currentTime;
  }
  const bufferPercent = hasDuration ? Math.max(0, Math.min(100, (bufferedEnd / duration) * 100)) : 0;
  el.style.setProperty("--media-slider-buffer", `${bufferPercent.toFixed(3)}%`);
  // The skin turns the fill transition off while playing; the stock time slider sets this attribute.
  el.toggleAttribute("data-playing", !paused && !seeking && !interacting);
}

function onStoreUpdate(): void {
  const store = props.store;
  if (!store) return;
  const { duration, buffered, paused, seeking } = store;
  const stateChanged =
    paused !== lastPaused ||
    seeking !== lastSeeking ||
    duration !== lastDuration ||
    (buffered.at(-1)?.[1] ?? 0) !== lastBufferedEnd;
  if (!stateChanged && !paused && !seeking && performance.now() - lastSyncAt < PLAYING_SYNC_INTERVAL_MS) return;
  syncFromStore();
}

function onValueChange(event: CustomEvent<{ value: number }>): void {
  interacting = true;
  showTime(event.detail.value);
}

/** The only place that seeks: a pointer release or a key step. Dragging never reaches the media. */
function onValueCommit(event: CustomEvent<{ value: number }>): void {
  interacting = false;
  const store = props.store;
  if (!store?.target) return;
  void store.seek(event.detail.value);
  syncFromStore();
}

function onPointerMove(event: PointerEvent): void {
  const el = slider.value;
  const store = props.store;
  if (interacting || event.pointerType === "touch" || !el || !store) return;
  const rect = el.getBoundingClientRect();
  if (rect.width <= 0) return;
  const ratio = Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width));
  showTime(ratio * store.duration);
}

watch(
  () => props.store,
  (store) => {
    unsubscribe?.();
    unsubscribe = null;
    interacting = false;
    if (!store) return;
    syncFromStore();
    unsubscribe = store.subscribe(onStoreUpdate);
  },
  { immediate: true, flush: "post" },
);

onMounted(syncFromStore);

onBeforeUnmount(() => {
  unsubscribe?.();
  unsubscribe = null;
});

defineExpose({ getElement: () => slider.value });
</script>
