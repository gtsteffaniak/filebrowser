<template>
  <span v-if="isBlank" class="details-muted">—</span>
  <div v-else class="table-value-cell">
    <span
      :class="badgeClasses"
      @click.stop="onBadgeClick"
      @touchend.stop="onBadgeTouchEnd"
      @mouseenter="onBadgeMouseEnter"
      @mouseleave="hideTooltip"
    >{{ displayText }}</span>
  </div>
</template>

<script>
import ActivityTableValueInfo from "@/components/tools/activity/ActivityTableValueInfo.vue";
import {
  hideInteractiveTooltip,
  onComponentTooltipClick,
  onComponentTooltipTouchEnd,
  showHoverComponentTooltip,
} from "@/utils/ui/tooltipHelp.ts";

/** @typedef {import("@/utils/ui/tooltipHelp.ts").TooltipEventSource} TooltipEventSource */
/** @typedef {import("@/utils/ui/tooltipHelp.ts").TooltipInteractionEvent} TooltipInteractionEvent */
/** @typedef {import("@/utils/ui/tooltipHelp.ts").ComponentTooltipInteractionOptions} ComponentTooltipInteractionOptions */

export default {
  name: "ActivityTableValueCell",
  props: {
    value: {
      type: [String, Number],
      default: "",
    },
    display: {
      type: String,
      default: "",
    },
    label: {
      type: String,
      default: "",
    },
    tooltip: {
      type: String,
      default: "",
    },
    variant: {
      type: String,
      default: "default",
      validator: (value) => value === "default" || value === "eventType",
    },
    badgeClass: {
      type: [String, Array, Object],
      default: "",
    },
  },
  computed: {
    isBlank() {
      if (this.value === null || this.value === undefined) {
        return true;
      }
      if (typeof this.value === "number") {
        return false;
      }
      return String(this.value).trim() === "";
    },
    displayText() {
      if (this.display) {
        return this.display;
      }
      if (typeof this.value === "number") {
        return String(this.value);
      }
      return this.value || "";
    },
    tooltipText() {
      return this.tooltip || this.displayText;
    },
    badgeClasses() {
      if (this.variant === "eventType") {
        return ["event-type-badge", "border-radius", this.badgeClass].filter(Boolean);
      }
      return ["table-value-badge", "detail-badge", "border-radius"];
    },
  },
  methods: {
    /**
     * @param {TooltipEventSource} event
     * @returns {void}
     */
    showComponentTooltip(event) {
      const text = this.tooltipText;
      if (!text || !this.label) {
        return;
      }
      showHoverComponentTooltip({
        component: ActivityTableValueInfo,
        componentProps: {
          label: this.label,
          value: text,
        },
        event,
        width: "22rem",
      });
    },
    /**
     * @param {TooltipInteractionEvent} event
     * @returns {void}
     */
    onBadgeClick(event) {
      const text = this.tooltipText;
      if (!text || !this.label) {
        return;
      }
      onComponentTooltipClick(this.badgeTooltipOptions(event, text));
    },
    /**
     * @param {TooltipInteractionEvent} event
     * @returns {void}
     */
    onBadgeTouchEnd(event) {
      const text = this.tooltipText;
      if (!text || !this.label) {
        return;
      }
      onComponentTooltipTouchEnd(this.badgeTooltipOptions(event, text));
    },
    /**
     * @param {TooltipInteractionEvent} event
     * @param {string} text
     * @returns {ComponentTooltipInteractionOptions}
     */
    badgeTooltipOptions(event, text) {
      return {
        event,
        component: ActivityTableValueInfo,
        componentProps: {
          label: this.label,
          value: text,
        },
        width: "22rem",
      };
    },
    /**
     * @param {TooltipEventSource} event
     * @returns {void}
     */
    onBadgeMouseEnter(event) {
      this.showComponentTooltip(event);
    },
    hideTooltip() {
      hideInteractiveTooltip();
    },
  },
};
</script>
