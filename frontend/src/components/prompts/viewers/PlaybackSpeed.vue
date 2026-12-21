<template>
  <div class="card-content playback-speed-content settings-items">
    <div class="speed-block">
      <span class="speed-value">{{ t("player.playbackSpeed.speedValue", { value: speed.toFixed(2) }) }}</span>
      <div class="slider-row">
        <button type="button" class="button button--flat" :aria-label="t('general.decrease')" :title="t('general.decrease')" @click="stepPlaybackSpeed(-1)">−</button>
        <input type="range" :min="SPEED_MIN" :max="SPEED_MAX" :step="SPEED_STEP" :value="speed" :aria-label="t('player.playbackSpeed.speed')" @input="onSpeedInput" @wheel.prevent="onSpeedWheel" />
        <button type="button" class="button button--flat" :aria-label="t('general.increase')" :title="t('general.increase')" @click="stepPlaybackSpeed(1)">+</button>
      </div>
    </div>
    <ToggleSwitch
      class="item"
      :name="t('player.playbackSpeed.changePitch')"
      :description="t('player.playbackSpeed.changePitchDescription')"
      :model-value="changePitch"
      @update:model-value="setPlaybackSpeedState({ changePitch: $event })"
    />
    <ToggleSwitch
      v-if="changePitch"
      class="item"
      :name="t('player.playbackSpeed.manualPitch')"
      :description="t('player.playbackSpeed.manualPitchDescription')"
      :disabled="!pitchShiftSupported"
      :model-value="manualPitchActive"
      @update:model-value="setPlaybackSpeedState({ manualPitch: $event })"
    />
    <div v-if="manualPitchActive" class="speed-block">
      <span class="speed-value">
        <template v-if="pitchShiftFailed"><del class="requested-pitch">{{ pitchPercent }}%</del> {{ unshiftedPercent }}%</template>
        <template v-else>{{ pitchPercent }}%</template>
      </span>
      <div class="slider-row">
        <button type="button" class="button button--flat" :aria-label="t('general.decrease')" :title="t('general.decrease')" @click="stepPitch(-1)">−</button>
        <input type="range" :min="PITCH_MIN" :max="PITCH_MAX" :step="PITCH_STEP" :value="pitchPercent" :aria-label="t('player.playbackSpeed.pitch')" @input="onPitchInput" @wheel.prevent="onPitchWheel" />
        <button type="button" class="button button--flat" :aria-label="t('general.increase')" :title="t('general.increase')" @click="stepPitch(1)">+</button>
      </div>
    </div>
  </div>
  <div class="card-actions">
    <button type="button" class="button button--flat button--grey" :aria-label="t('general.reset')" :title="t('general.reset')" @click="resetPlaybackSpeedState">
      {{ t("general.reset") }}
    </button>
    <button type="button" class="button button--flat" :aria-label="t('general.ok')" :title="t('general.ok')" @click="close">
      {{ t("general.ok") }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, toRefs } from "vue";
import ToggleSwitch from "@/components/ui/controls/ToggleSwitch.vue";
import {
  PITCH_BUTTON_STEP,
  PITCH_MAX,
  PITCH_MIN,
  PITCH_STEP,
  SPEED_MAX,
  SPEED_MIN,
  SPEED_STEP,
  playbackSpeed,
  resetPlaybackSpeedState,
  setPlaybackSpeedState,
  stepPlaybackSpeed,
} from "@/composables/player/usePlaybackSpeed.ts";
import { useI18n } from "@/i18n/index.ts";
import { unshiftedElement } from "@/player/audio/mediaAudioGraph.ts";
import { isPitchShiftSupported } from "@/player/audio/pitchShifter.ts";
import { mutations } from "@/store/index.ts";

const props = withDefaults(defineProps<{ promptId?: string | number | null }>(), { promptId: null });

defineOptions({ name: "PlaybackSpeed" });

const { t } = useI18n();
const { speed, changePitch, manualPitch, pitchPercent } = toRefs(playbackSpeed);

const pitchShiftSupported = isPitchShiftSupported();
const manualPitchActive = computed(() => changePitch.value && manualPitch.value && pitchShiftSupported);

const pitchShiftFailed = computed(() => unshiftedElement.value !== null);
const unshiftedPercent = computed(() => Math.round(speed.value * 100));

const clamp = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value));

function onSpeedInput(event: Event): void {
  setPlaybackSpeedState({ speed: Number((event.target as HTMLInputElement).value) });
}

function onSpeedWheel(event: WheelEvent): void {
  const next = speed.value - Math.sign(event.deltaY) * SPEED_STEP;
  setPlaybackSpeedState({ speed: Math.round(clamp(next, SPEED_MIN, SPEED_MAX) * 100) / 100 });
}

function onPitchInput(event: Event): void {
  setPlaybackSpeedState({ pitchPercent: Number((event.target as HTMLInputElement).value) });
}

function onPitchWheel(event: WheelEvent): void {
  setPlaybackSpeedState({ pitchPercent: clamp(pitchPercent.value - Math.sign(event.deltaY) * PITCH_STEP, PITCH_MIN, PITCH_MAX) });
}

function stepPitch(direction: number): void {
  setPlaybackSpeedState({ pitchPercent: clamp(pitchPercent.value + direction * PITCH_BUTTON_STEP, PITCH_MIN, PITCH_MAX) });
}

function close(): void {
  mutations.closeTopPrompt(props.promptId === null ? undefined : Number(props.promptId));
}
</script>

<style scoped>
.playback-speed-content {
  display: flex;
  flex-direction: column;
  gap: 0.5em;
  min-width: 0;
  padding: 0 0.75em;
}

.speed-block {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 0.25em;
  padding: 0.75em 0;
}

.speed-value {
  color: var(--textPrimary);
  font-size: 1.6em;
  font-variant-numeric: tabular-nums;
}

.requested-pitch {
  color: var(--textSecondary);
}

.slider-row {
  display: flex;
  align-items: center;
  gap: 0.6em;
  width: 100%;
}

.slider-row input[type="range"] {
  flex: 1;
  min-width: 0;
}

.slider-row .button {
  min-width: 2.2em;
  font-size: 1.2em;
}

.settings-items .item {
  padding-top: 0.75em;
  padding-bottom: 0.75em;
}
</style>
