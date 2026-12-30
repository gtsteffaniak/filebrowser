<template>
  <i
    :class="[iconClasses, { 'tooltip-info-icon--pressed': pressed }]"
    :aria-label="ariaLabel || undefined"
    @click.stop="onClick"
    @touchstart.stop="onTouchStart"
    @touchend.stop="onTouchEnd"
    @touchcancel.stop="onTouchCancel"
    @mouseenter="onMouseEnter"
    @mouseleave="onMouseLeave"
  >
    {{ icon }}
  </i>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";
import {
  onTooltipHelpClick,
  onTooltipHelpMouseEnter,
  onTooltipHelpMouseLeave,
  onTooltipHelpTouchEnd,
  useTapForTooltip,
} from "@/utils/ui/tooltipHelp.ts";

const props = withDefaults(
  defineProps<{
    text: string;
    icon?: string;
    iconStyle?: "outlined" | "symbols";
    iconClass?: string;
    ariaLabel?: string;
  }>(),
  {
    icon: "help",
    iconStyle: "outlined",
    iconClass: "",
    ariaLabel: "",
  },
);

const pressed = ref(false);

const iconClasses = computed<string[]>(() => [
  "no-select",
  "tooltip-info-icon",
  props.iconStyle === "symbols" ? "material-symbols" : "material-symbols-outlined",
  props.iconClass,
]);

function onClick(event: MouseEvent): void {
  onTooltipHelpClick(event, props.text);
}

function onTouchStart(): void {
  if (useTapForTooltip()) {
    pressed.value = true;
  }
}

function onTouchEnd(event: TouchEvent): void {
  pressed.value = false;
  onTooltipHelpTouchEnd(event, props.text);
}

function onTouchCancel(): void {
  pressed.value = false;
}

function onMouseEnter(event: MouseEvent): void {
  onTooltipHelpMouseEnter(event, props.text);
}

function onMouseLeave(): void {
  pressed.value = false;
  onTooltipHelpMouseLeave();
}
</script>

<style src="@/css/components/HelpTooltipIcon.css"></style>
