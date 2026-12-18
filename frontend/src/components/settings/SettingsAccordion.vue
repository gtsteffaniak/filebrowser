<template>
  <div class="settings-accordion">
    <slot />
  </div>
</template>

<script>
export const SETTINGS_ACCORDION_KEY = Symbol("settingsAccordion");

export default {
  name: "SettingsAccordion",
  props: {
    modelValue: {
      type: String,
      default: null,
    },
  },
  emits: {
    "update:modelValue": (name) => name === null || typeof name === "string",
  },
  /** @returns {Record<symbol, { expanded: () => string | null, toggle: (name: string) => void }>} */
  provide() {
    return {
      [SETTINGS_ACCORDION_KEY]: {
        expanded: () => this.modelValue,
        toggle: (name) => {
          const next = this.modelValue === name ? null : name;
          this.$emit("update:modelValue", next);
        },
      },
    };
  },
};
</script>
