<template>
  <media-menu
    id="player-settings-menu"
    side="top"
    align="center"
    class="media-popup media-popup-surface media-menu-popup media-menu-resizable-popup"
  >
    <media-menu-content class="media-menu-content">
      <media-menu-item v-if="showCaptions" commandfor="player-menu-captions" class="media-menu-trigger-item">
        <media-icon family="neutral" name="captions-off" class="media-menu-trigger-item-icon"></media-icon>
        <!-- i18n-ignore -->
        <media-text token="menu.captions">Captions</media-text>
        <span class="media-menu-hint">
          <span data-part="value" class="media-menu-hint-label"></span>
          <media-icon family="neutral" name="chevron" class="media-menu-forward-chevron"></media-icon>
        </span>
      </media-menu-item>
      <media-menu-item v-if="showCaptions" commandfor="player-menu-caption-size" class="media-menu-trigger-item">
        <media-icon family="neutral" name="captions-on" class="media-menu-trigger-item-icon"></media-icon>
        <span>{{ t("player.captionSize") }}</span>
        <span class="media-menu-hint">
          <span class="media-menu-hint-label">{{ getCaptionSizeLabel(captionSize, t) }}</span>
          <media-icon family="neutral" name="chevron" class="media-menu-forward-chevron"></media-icon>
        </span>
      </media-menu-item>
      <media-menu-item commandfor="player-menu-speed" class="media-menu-trigger-item">
        <media-icon family="neutral" name="speed" class="media-menu-trigger-item-icon"></media-icon>
        <!-- i18n-ignore -->
        <media-text token="menu.speed">Speed</media-text>
        <span class="media-menu-hint">
          <span data-part="value" class="media-menu-hint-label"></span>
          <media-icon family="neutral" name="chevron" class="media-menu-forward-chevron"></media-icon>
        </span>
      </media-menu-item>
      <media-menu-item commandfor="player-menu-playback" class="media-menu-trigger-item" data-testid="player-menu-playback">
        <media-icon family="neutral" name="switches" class="media-menu-trigger-item-icon"></media-icon>
        <span>{{ t("player.playbackMode") }}</span>
        <span class="media-menu-hint">
          <span class="media-menu-hint-label">{{ getModeLabel(playbackMode) }}</span>
          <media-icon family="neutral" name="chevron" class="media-menu-forward-chevron"></media-icon>
        </span>
      </media-menu-item>
      <media-menu-item commandfor="player-menu-loop" class="media-menu-trigger-item" data-testid="player-menu-loop">
        <media-icon family="neutral" name="restart" class="media-menu-trigger-item-icon"></media-icon>
        <span>{{ t("player.loop") }}</span>
        <span class="media-menu-hint">
          <span class="media-menu-hint-label">{{ getLoopLabel(loop) }}</span>
          <media-icon family="neutral" name="chevron" class="media-menu-forward-chevron"></media-icon>
        </span>
      </media-menu-item>
      <media-menu-item
        v-if="transcode"
        commandfor="player-menu-transcode"
        class="media-menu-trigger-item"
        data-testid="player-menu-transcode"
      >
        <media-icon family="neutral" name="quality" class="media-menu-trigger-item-icon"></media-icon>
        <span>{{ t("general.transcode", { suffix: "" }) }}</span>
        <span class="media-menu-hint">
          <span class="media-menu-hint-label">{{ currentTranscodeLabel }}</span>
          <media-icon family="neutral" name="chevron" class="media-menu-forward-chevron"></media-icon>
        </span>
      </media-menu-item>
    </media-menu-content>

    <media-menu-content v-if="showCaptions" id="player-menu-captions" class="media-menu-content">
      <media-menu-item class="media-menu-back-item">
        <media-icon family="neutral" name="chevron" class="media-menu-back-chevron"></media-icon>
        <!-- i18n-ignore -->
        <media-text token="menu.captions">Captions</media-text>
      </media-menu-item>
      <media-menu-separator class="media-menu-separator"></media-menu-separator>
      <media-captions-radio-group
        v-radio-item-template="true"
        class="media-menu-radio-group"
        @value-change="onRadioChange($event, onCaptions)"
      ></media-captions-radio-group>
    </media-menu-content>

    <media-menu-content v-if="showCaptions" id="player-menu-caption-size" class="media-menu-content">
      <media-menu-item class="media-menu-back-item">
        <media-icon family="neutral" name="chevron" class="media-menu-back-chevron"></media-icon>
        <span>{{ t("player.captionSize") }}</span>
      </media-menu-item>
      <media-menu-separator class="media-menu-separator"></media-menu-separator>
      <media-menu-radio-group
        class="media-menu-radio-group"
        :value="captionSize"
        @value-change="onRadioChange($event, onCaptionSize)"
      >
        <media-menu-radio-item
          v-for="id in CAPTION_SIZE_IDS"
          :key="id"
          :value="id"
          class="media-menu-radio-item"
          :data-testid="`player-menu-caption-size-${id}`"
        >
          <span>{{ getCaptionSizeLabel(id, t) }}</span>
          <media-menu-item-indicator force-mount class="media-menu-item-indicator">
            <media-icon family="neutral" name="check" class="media-menu-radio-item-icon"></media-icon>
          </media-menu-item-indicator>
        </media-menu-radio-item>
      </media-menu-radio-group>
    </media-menu-content>

    <media-menu-content id="player-menu-speed" class="media-menu-content">
      <media-menu-item class="media-menu-back-item">
        <media-icon family="neutral" name="chevron" class="media-menu-back-chevron"></media-icon>
        <!-- i18n-ignore -->
        <media-text token="menu.speed">Speed</media-text>
      </media-menu-item>
      <media-menu-separator class="media-menu-separator"></media-menu-separator>
      <media-playback-rate-radio-group
        v-radio-item-template="false"
        class="media-menu-radio-group"
        @value-change="onRadioChange($event, onSpeed)"
      ></media-playback-rate-radio-group>
    </media-menu-content>

    <media-menu-content id="player-menu-playback" class="media-menu-content">
      <media-menu-item class="media-menu-back-item">
        <media-icon family="neutral" name="chevron" class="media-menu-back-chevron"></media-icon>
        <span>{{ t("player.playbackMode") }}</span>
      </media-menu-item>
      <media-menu-separator class="media-menu-separator"></media-menu-separator>
      <media-menu-radio-group
        class="media-menu-radio-group"
        :value="playbackMode"
        @value-change="onRadioChange($event, onPlaybackMode)"
      >
        <media-menu-radio-item
          v-for="mode in PLAYBACK_MODES"
          :key="mode"
          :value="mode"
          class="media-menu-radio-item"
          :data-testid="`player-menu-playback-${mode}`"
        >
          <span>{{ getModeLabel(mode) }}</span>
          <media-menu-item-indicator force-mount class="media-menu-item-indicator">
            <media-icon family="neutral" name="check" class="media-menu-radio-item-icon"></media-icon>
          </media-menu-item-indicator>
        </media-menu-radio-item>
      </media-menu-radio-group>
    </media-menu-content>

    <media-menu-content id="player-menu-loop" class="media-menu-content">
      <media-menu-item class="media-menu-back-item">
        <media-icon family="neutral" name="chevron" class="media-menu-back-chevron"></media-icon>
        <span>{{ t("player.loop") }}</span>
      </media-menu-item>
      <media-menu-separator class="media-menu-separator"></media-menu-separator>
      <media-menu-radio-group
        class="media-menu-radio-group"
        :value="loop"
        @value-change="onRadioChange($event, onLoop)"
      >
        <media-menu-radio-item
          v-for="value in LOOP_MODES"
          :key="value"
          :value="value"
          class="media-menu-radio-item"
          :data-testid="`player-menu-loop-${value}`"
        >
          <span>{{ getLoopLabel(value) }}</span>
          <media-menu-item-indicator force-mount class="media-menu-item-indicator">
            <media-icon family="neutral" name="check" class="media-menu-radio-item-icon"></media-icon>
          </media-menu-item-indicator>
        </media-menu-radio-item>
      </media-menu-radio-group>
    </media-menu-content>

    <media-menu-content v-if="transcode" id="player-menu-transcode" class="media-menu-content">
      <media-menu-item class="media-menu-back-item">
        <media-icon family="neutral" name="chevron" class="media-menu-back-chevron"></media-icon>
        <span>{{ t("general.transcode", { suffix: "" }) }}</span>
      </media-menu-item>
      <media-menu-separator class="media-menu-separator"></media-menu-separator>
      <media-menu-radio-group
        class="media-menu-radio-group"
        :value="transcode.mode"
        @value-change="onRadioChange($event, onTranscodeMode)"
      >
        <media-menu-radio-item
          v-for="option in transcode.options"
          :key="option.value"
          :value="option.value"
          :disabled="transcode.disabled"
          class="media-menu-radio-item"
          :data-testid="`player-menu-transcode-${option.value}`"
        >
          <span>{{ option.label }}</span>
          <media-menu-item-indicator force-mount class="media-menu-item-indicator">
            <media-icon family="neutral" name="check" class="media-menu-radio-item-icon"></media-icon>
          </media-menu-item-indicator>
        </media-menu-radio-item>
      </media-menu-radio-group>
    </media-menu-content>
  </media-menu>
</template>

<script setup lang="ts">
import { computed, type Directive } from "vue";
import { useI18n } from "@/i18n/index.ts";
import { getCaptionSizeLabel } from "@/composables/player/useCaptionSize.ts";
import { CAPTION_SIZE_IDS, type CaptionSize, isCaptionSize } from "@/composables/player/playerStorage.ts";
import { getLoopLabel, getModeLabel } from "@/player/playback/playbackQueue.ts";
import type { PlaybackLoop, PlaybackMode } from "@/types/media.ts";

interface TranscodeMenu {
  mode: string;
  options: { value: string; label: string }[];
  disabled: boolean;
}

const props = withDefaults(
  defineProps<{
    showCaptions?: boolean;
    captionSize?: CaptionSize;
    playbackMode: PlaybackMode;
    loop: PlaybackLoop;
    transcode?: TranscodeMenu | null;
  }>(),
  { showCaptions: false, captionSize: "medium", transcode: null },
);

const emit = defineEmits<{
  captions: [value: string];
  captionSize: [value: CaptionSize];
  speed: [rate: number];
  playbackMode: [value: PlaybackMode];
  loop: [value: PlaybackLoop];
  transcodeMode: [value: string];
}>();

const { t } = useI18n();

/** Fills each generated caption item's language badge from its `<track data-badge>` */
function fillCaptionLanguages(group: HTMLElement): void {
  const video = (group.closest("media-container") ?? document).querySelector("video");
  const tracks = Array.from(video?.querySelectorAll<HTMLTrackElement>('track[kind="captions"], track[kind="subtitles"]') ?? []);
  const items = Array.from(group.querySelectorAll<HTMLElement>('media-menu-radio-item:not([data-track="off"])'));
  for (const [index, item] of items.entries()) {
    const part = item.querySelector<HTMLElement>('[data-part~="lang"]');
    if (!part) continue;
    const badge = tracks[index]?.dataset.badge ?? "";
    part.textContent = badge;
    part.hidden = !badge;
  }
}

const captionLanguageObservers = new WeakMap<HTMLElement, MutationObserver>();

const vRadioItemTemplate: Directive<HTMLElement, boolean> = {
  mounted(el, binding) {
    if (!binding.value) return;
    const observer = new MutationObserver(() => fillCaptionLanguages(el));
    observer.observe(el, { childList: true });
    captionLanguageObservers.set(el, observer);
    fillCaptionLanguages(el);
  },
  unmounted(el) {
    captionLanguageObservers.get(el)?.disconnect();
    captionLanguageObservers.delete(el);
  },
  created(el, binding) {
    const template = document.createElement("template");
    template.innerHTML = `<media-menu-radio-item class="media-menu-radio-item">
<span data-part="label"></span>${binding.value ? '\n<span data-part="lang" class="media-menu-badge media-menu-lang-badge" hidden></span>\n<span data-part="badge" class="media-menu-badge"></span>' : ""}
<media-menu-item-indicator force-mount class="media-menu-item-indicator">
<media-icon family="neutral" name="check" class="media-menu-radio-item-icon"></media-icon>
</media-menu-item-indicator>
</media-menu-radio-item>`;
    el.append(template);
  },
};

const PLAYBACK_MODES: readonly PlaybackMode[] = ["single", "sequential", "shuffle"];
const LOOP_MODES: readonly PlaybackLoop[] = ["off", "all", "single"];

const currentTranscodeLabel = computed(
  () => props.transcode?.options.find((option) => option.value === props.transcode?.mode)?.label ?? "",
);

function onRadioChange(event: Event, apply: (value: string) => void): void {
  if (event instanceof CustomEvent && typeof event.detail?.value === "string") {
    apply(event.detail.value);
  }
}

function onCaptions(value: string): void {
  emit("captions", value);
}

function onSpeed(value: string): void {
  const rate = Number(value);
  if (Number.isFinite(rate)) emit("speed", rate);
}

function onCaptionSize(value: string): void {
  if (isCaptionSize(value)) emit("captionSize", value);
}

function onPlaybackMode(value: string): void {
  const mode = PLAYBACK_MODES.find((known) => known === value);
  if (mode) emit("playbackMode", mode);
}

function onLoop(value: string): void {
  const next = LOOP_MODES.find((known) => known === value);
  if (next) emit("loop", next);
}

function onTranscodeMode(value: string): void {
  emit("transcodeMode", value);
}
</script>
