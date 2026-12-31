<template>
  <div class="theme-basic">
    <section class="settings-items">
      <div class="item basic-row">
        <label for="theme-accent">{{ accent.label }}</label>
        <button type="button" class="action" :aria-label="resetLabel(accent.label)" :title="resetLabel(accent.label)" :disabled="disabled || !isSet(accent.name)" @click="reset(accent.name)">
          <i class="material-symbols">replay</i>
        </button>
        <input
          id="theme-accent"
          type="color"
          :value="colorOf(accent).slice(0, 7)"
          :disabled="disabled"
          @input="emit('preview', withColor(accent, $event))"
          @change="emit('commit', withColor(accent, $event))"
        />
      </div>
      <div v-for="slider in sliders" :key="slider.name" class="item basic-row">
        <label :for="`theme${slider.name}`">{{ slider.label }}</label>
        <button type="button" class="action" :aria-label="resetLabel(slider.label)" :title="resetLabel(slider.label)" :disabled="disabled || !isSet(slider.name)" @click="reset(slider.name)">
          <i class="material-symbols">replay</i>
        </button>
        <input
          :id="`theme${slider.name}`"
          type="range"
          :min="slider.min"
          :max="slider.max"
          :step="slider.step"
          :value="sizeOf(slider) ?? slider.fallback"
          :disabled="disabled || sizeOf(slider) === undefined"
          @input="emit('preview', withSize(slider, $event))"
          @change="emit('commit', withSize(slider, $event))"
          @wheel="onRangeWheel"
        />
        <output :title="getThemeVar(source, ':root', slider.name)">{{ sizeLabel(slider) }}</output>
      </div>
    </section>
    <section class="settings-items">
      <h3>{{ t("tools.themeStudio.colors") }}</h3>
      <SlidingTabs :model-value="dark ? 'dark' : 'light'" :tabs="modeTabs" @update:model-value="emit('update:dark', $event === 'dark')" />
      <div v-for="color in colors" :key="color.name" class="item basic-row">
        <label :for="`theme${color.name}`">{{ color.label }}</label>
        <button type="button" class="action" :aria-label="resetLabel(color.label)" :title="resetLabel(color.label)" :disabled="disabled || !isSet(color.name)" @click="reset(color.name)">
          <i class="material-symbols">replay</i>
        </button>
        <input
          :id="`theme${color.name}`"
          type="color"
          :value="colorOf(color).slice(0, 7)"
          :disabled="disabled"
          @input="emit('preview', withColor(color, $event))"
          @change="emit('commit', withColor(color, $event))"
        />
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "@/i18n/index.ts";
import SlidingTabs from "@/components/ui/controls/SlidingTabs.vue";
import { useRangeWheel } from "@/composables/ui/useRangeWheel.ts";
import { getEffectiveThemeVar, getThemeVar, removeThemeVar, setThemeVar, type ThemeScope } from "@/utils/ui/themeVars.ts";

interface ColorVar {
  name: string;
  label: string;
  light: string;
  dark?: string;
}

interface SizeVar {
  name: string;
  label: string;
  fallback: number;
  min: number;
  max: number;
  step: number;
  unit: string;
}

const props = defineProps<{ source: string; dark: boolean; disabled: boolean }>();
const emit = defineEmits<{
  preview: [source: string];
  commit: [source: string];
  "update:dark": [dark: boolean];
}>();
const { t } = useI18n();
const { onRangeWheel, cancelWheelCommit } = useRangeWheel();
// Defaults from css/_variables.css and public/css/variables.css
const accent: ColorVar = { name: "--primaryColor", label: t("tools.themeStudio.accentColor"), light: "#2196f3" };
const colors: ColorVar[] = [
  { name: "--background", label: t("tools.themeStudio.background"), light: "#f5f5f5", dark: "#141d24" },
  { name: "--alt-background", label: t("tools.themeStudio.panelColor"), light: "#dddddd", dark: "#283136" },
  { name: "--surfacePrimary", label: t("tools.themeStudio.surfacePrimary"), light: "#ebebeb", dark: "#20292f" },
  { name: "--surfaceSecondary", label: t("tools.themeStudio.surfaceSecondary"), light: "#d3d3d3", dark: "#3a4147" },
  { name: "--textPrimary", label: t("tools.themeStudio.textPrimary"), light: "#546e7a", dark: "#ffffffde" },
  { name: "--textSecondary", label: t("tools.themeStudio.textSecondary"), light: "#808080", dark: "#ffffff99" },
  { name: "--divider", label: t("tools.themeStudio.divider"), light: "#b0b0b080", dark: "#ffffff1f" },
  { name: "--hoverOverlay", label: t("tools.themeStudio.hoverColor"), light: "#0000001a", dark: "#ffffff1f" },
];
const sliders: SizeVar[] = [
  { name: "--borderRadius", label: t("tools.themeStudio.cornerRadius"), fallback: 0.85, min: 0, max: 3, step: 0.05, unit: "rem" },
  { name: "--borderWidth", label: t("tools.themeStudio.borderWidth"), fallback: 2, min: 0, max: 12, step: 1, unit: "px" },
  { name: "--panel-opacity", label: t("tools.themeStudio.panelOpacity"), fallback: 85, min: 20, max: 100, step: 1, unit: "%" },
  { name: "--panel-blur-radius", label: t("tools.themeStudio.panelBlur"), fallback: 8, min: 0, max: 32, step: 1, unit: "px" },
];

const PX_PER_UNIT: Record<string, number> = {
  px: 1, rem: 16, pt: 96 / 72, pc: 16, in: 96, cm: 96 / 2.54, mm: 96 / 25.4, q: 96 / 101.6,
};

const context = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
const modeTabs = computed(() => [
  { id: "light", label: t("share.light") },
  { id: "dark", label: t("share.dark") },
]);

const scopeOf = (color: ColorVar): ThemeScope => (color.dark && props.dark ? ".dark-mode" : ":root");
const defaultOf = (color: ColorVar) => (props.dark && color.dark ? color.dark : color.light);

// Color inputs only take #rrggbb, so hand-written values are normalized through a canvas.
function toHex(value: string, fallback: string): string {
  if (/^#[0-9a-f]{6}([0-9a-f]{2})?$/i.test(value)) return value;
  if (!context) return fallback;
  context.fillStyle = fallback.slice(0, 7);
  context.fillStyle = value;
  const parsed = String(context.fillStyle);
  if (parsed.startsWith("#")) return parsed;
  let [r = 0, g = 0, b = 0, a = 1] = parsed.match(/[\d.]+/g)?.map(Number) ?? [];
  if (!/^rgba?\(/i.test(parsed)) {
    context.clearRect(0, 0, 1, 1);
    context.fillRect(0, 0, 1, 1);
    [r = 0, g = 0, b = 0, a = 0] = context.getImageData(0, 0, 1, 1).data;
    a /= 255;
  }
  const channels = a < 1 ? [r, g, b, Math.round(a * 255)] : [r, g, b];
  return `#${channels.map((channel) => channel.toString(16).padStart(2, "0")).join("")}`;
}

function colorOf(color: ColorVar): string {
  const fallback = defaultOf(color);
  return toHex(getEffectiveThemeVar(props.source, scopeOf(color), color.name) ?? fallback, fallback);
}

function withColor(color: ColorVar, event: Event): string {
  const value = (event.target as HTMLInputElement).value + colorOf(color).slice(7);
  // the accent needs !important to win the profile color which is set inline.
  // (prob gonna change, because shows the selected color with the theme accent, perhaps will be similar to the halloween theme).
  if (!color.dark) return setThemeVar(props.source, ":root", color.name, value, true);
  const next = setThemeVar(props.source, scopeOf(color), color.name, value);
  if (props.dark) return next;
  return setThemeVar(next, ".dark-mode", color.name, getEffectiveThemeVar(props.source, ".dark-mode", color.name) ?? color.dark);
}

function sizeOf(slider: SizeVar): number | undefined {
  const value = getThemeVar(props.source, ":root", slider.name);
  if (value === undefined) return slider.fallback;
  const [, amount, unit = ""] = value.match(/^([+-]?(?:\d*\.)?\d+(?:e[+-]?\d+)?)([a-z]*|%)$/i) ?? [];
  if (amount === undefined) return undefined;
  const size = Number(amount);
  const from = unit.toLowerCase();
  if (from === slider.unit) return size;
  const fromPx = PX_PER_UNIT[from];
  const toPx = PX_PER_UNIT[slider.unit];
  if (fromPx && toPx) return Number(((size * fromPx) / toPx).toFixed(3));
  return size === 0 && !from && toPx ? 0 : undefined;
}

function sizeLabel(slider: SizeVar): string {
  const size = sizeOf(slider);
  return size === undefined ? "—" : `${size}${slider.unit}`;
}

function withSize(slider: SizeVar, event: Event): string {
  const value = (event.target as HTMLInputElement).value + slider.unit;
  return setThemeVar(props.source, ":root", slider.name, value);
}

const isSet = (name: string) =>
  getThemeVar(props.source, ":root", name) !== undefined || getThemeVar(props.source, ".dark-mode", name) !== undefined;

const resetLabel = (label: string) => `${t("general.reset")}: ${label}`;

function reset(name: string) {
  cancelWheelCommit();
  emit("commit", removeThemeVar(removeThemeVar(props.source, ":root", name), ".dark-mode", name));
}
</script>

<style scoped>
.theme-basic {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 0 0.5em 4.5em;
}

.theme-basic h3 {
  font-size: 1em;
  text-align: center;
}

.settings-items > .basic-row {
  display: flex;
  align-items: center;
  gap: 0.75em;
  padding: 0.5em 1em;
  min-height: 3.25em;
}

.basic-row label {
  flex: 1;
}

.basic-row input[type="color"] {
  width: 3em;
  height: 2em;
  padding: 0;
  border: 0;
  background: none;
  cursor: pointer;
}

.basic-row output {
  width: 4.5em;
  text-align: right;
  color: var(--textSecondary);
}

.sliding-tabs {
  margin-bottom: 0.25em;
}

.basic-row .action:disabled {
  visibility: hidden;
}
</style>
