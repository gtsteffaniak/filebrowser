<template>
  <div
    class="toggle-container"
    :class="{
      'toggle-container--enforceable': enforceable,
      'toggle-container--neutral': variant === 'neutral',
    }"
  >
    <div
      class="toggle-row toggle-row--value"
      :class="{
        'toggle-row--disabled': disabled,
        'border-radius': enforceable,
        'toggle-row--icon-mode': iconMode,
      }"
      @mouseenter="showValueRowTooltipIfNeeded"
      @mouseleave="hideTooltip"
    >
      <template v-if="iconMode">
        <div class="toggle-icon-cluster">
          <label class="switch switch--icon-mode">
            <input
              type="checkbox"
              :checked="modelValue"
              @change="updateValue"
              :aria-label="effectiveAriaLabel"
              :disabled="disabled"
            />
            <span class="slider round">
              <span class="slider-icons" aria-hidden="true">
                <i
                  class="slider-icon slider-icon--slot"
                  :class="[
                    iconClass,
                    { 'slider-icon--active': modelValue },
                  ]"
                >{{ onIcon }}</i>
                <i
                  class="slider-icon slider-icon--slot"
                  :class="[
                    iconClass,
                    { 'slider-icon--active': !modelValue },
                  ]"
                >{{ offIcon }}</i>
              </span>
              <span class="slider-knob" aria-hidden="true"></span>
            </span>
          </label>
        </div>
      </template>
      <template v-else>
        <div class="toggle-name-container">
          <span class="toggle-name">{{ name }}</span>
          <HelpTooltipIcon v-if="description" :text="description" />
        </div>
        <label class="switch">
          <input
            type="checkbox"
            :checked="modelValue"
            @change="updateValue"
            :aria-label="effectiveAriaLabel"
            :disabled="disabled"
          />
          <span class="slider round"></span>
          <span class="hidden">{{ effectiveAriaLabel }}</span>
        </label>
      </template>
    </div>
    <div
      v-if="enforceable"
      class="toggle-row toggle-row--enforced border-radius"
      :class="{ 'toggle-row--disabled': enforcementDisabled }"
    >
      <span class="enforced-label">{{ enforcedLabelText }}</span>
      <label class="switch">
        <input
          :id="enforcedInputId"
          type="checkbox"
          :checked="enforced"
          :disabled="enforcementDisabled"
          :aria-label="enforcedLabelText"
          @change="updateEnforced"
        />
        <span class="slider round"></span>
        <span class="hidden">{{ enforcedLabelText }}</span>
      </label>
    </div>
  </div>
</template>

<script>
import HelpTooltipIcon from "@/components/ui/tooltip/HelpTooltipIcon.vue";
import {
  hideInteractiveTooltip,
  showHoverTooltip,
} from "@/utils/ui/tooltipHelp.ts";

let enforcedIdCounter = 0;

/** @typedef {import("@/utils/ui/tooltipHelp.ts").TooltipEventSource} TooltipEventSource */

export default {
  name: "ToggleSwitch",
  components: { HelpTooltipIcon },
  props: {
    modelValue: {
      type: Boolean,
      required: true,
    },
    name: {
      type: String,
      required: true,
    },
    description: {
      type: String,
      required: false,
      default: "",
    },
    ariaLabel: {
      type: String,
      required: false,
      default: "",
    },
    disabled: {
      type: Boolean,
      required: false,
      default: false,
    },
    enforcementDisabled: {
      type: Boolean,
      required: false,
      default: false,
    },
    enforceable: {
      type: Boolean,
      default: false,
    },
    enforced: {
      type: Boolean,
      default: false,
    },
    enforcementLocked: {
      type: Boolean,
      default: false,
    },
    valueTooltip: {
      type: String,
      default: "",
    },
    variant: {
      type: String,
      default: "primary",
      validator: (v) => ["primary", "neutral"].includes(v),
    },
    offIcon: {
      type: String,
      default: "",
    },
    onIcon: {
      type: String,
      default: "",
    },
    iconOutlined: {
      type: Boolean,
      default: false,
    },
  },
  data() {
    enforcedIdCounter += 1;
    return {
      enforcedInputId: `toggle-enforced-${enforcedIdCounter}`,
    };
  },
  computed: {
    iconMode() {
      return Boolean(this.offIcon && this.onIcon);
    },
    iconClass() {
      return this.iconOutlined ? "material-symbols-outlined" : "material-symbols";
    },
    effectiveAriaLabel() {
      return this.ariaLabel || this.name;
    },
    enforcedLabelText() {
      return this.$t("general.enforce");
    },
  },
  emits: {
    "update:modelValue": (checked) => typeof checked === "boolean",
    "update:enforced": (enforced) => typeof enforced === "boolean",
  },
  methods: {
    updateValue(event) {
      this.$emit("update:modelValue", event.target.checked);
    },
    updateEnforced(event) {
      this.$emit("update:enforced", event.target.checked);
    },
    /**
     * @param {TooltipEventSource} event
     * @returns {void}
     */
    showValueRowTooltipIfNeeded(event) {
      if (!this.disabled) {
        return;
      }
      if (this.valueTooltip) {
        showHoverTooltip(this.valueTooltip, event);
        return;
      }
      if (this.enforcementLocked) {
        showHoverTooltip(this.$t("profileSettings.enforcedByAdmin"), event);
      }
    },
    hideTooltip() {
      hideInteractiveTooltip();
    },
  },
};
</script>

<style scoped src="@/css/components/ToggleSwitch.css"></style>
