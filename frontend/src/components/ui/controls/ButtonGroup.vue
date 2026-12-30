<template>
  <div @click="preventDefaults" class="button-group border-radius">
    <button v-if="isDisabled && buttons.length === 0" type="button" disabled>
      {{ disableMessage }}
    </button>
    <template v-else>
      <button
        v-for="(btn, index) in buttons"
        type="button"
        :key="index"
        class="clickable"
        :class="{ active: !actionMode && activeButton === index }"
        :disabled="isDisabled"
        @click="setActiveButton(index, btn.value)"
      >
        {{ btn.label }}
      </button>
    </template>
  </div>
</template>

<script>
export default {
  props: {
    disableMessage: {
      type: String,
      default: "No options for folders",
    },
    buttons: {
      type: Array,
      default: () => [],
    },
    isDisabled: {
      type: Boolean,
      default: false,
    },
    initialActive: {
      type: String,
      default: "",
    },
    /** When true, clicks always emit button-clicked (no toggle/active selection). */
    actionMode: {
      type: Boolean,
      default: false,
    },
  },
  emits: {
    "button-clicked": (_value) => true,
    "remove-button-clicked": (_value) => true,
    disableAll: () => true,
    enableAll: () => true,
  },
  data() {
    return {
      activeButton: null, // Initially no button is active
    };
  },
  methods: {
    preventDefaults(e) {
      e.preventDefault();
      e.stopPropagation();
    },
    setActiveButton(index, value) {
      if (this.isDisabled) {
        return;
      }
      if (this.actionMode) {
        this.$emit("button-clicked", value);
        return;
      }
      if (value === "type:folder" && this.activeButton !== index) {
        this.$emit("disableAll");
      }
      if (value === "type:folder" && this.activeButton === index) {
        this.$emit("enableAll");
      }
      if (value === "type:file" && this.activeButton !== index) {
        this.$emit("enableAll");
      }
      // If the clicked button is already active, de-select it
      if (this.activeButton === index) {
        this.activeButton = null;
        this.$emit("remove-button-clicked", value);
      } else {
        // Emit remove-button-clicked for all other indexes
        for (const [idx, button] of this.buttons.entries()) {
          if (idx !== index) {
            this.$emit("remove-button-clicked", button.value);
          }
        }
        this.activeButton = index;
        this.$emit("button-clicked", value);
      }
    },
  },
  watch: {
    initialActive: {
      immediate: true,
      handler(newVal) {
        if (this.actionMode) {
          this.activeButton = null;
          return;
        }
        // Find the button whose value matches initialActive
        const initialIndex = this.buttons.findIndex((btn) => btn.value === newVal);
        this.activeButton = initialIndex !== -1 ? initialIndex : null; // Set to matching button index or null
      },
    },
  },
};
</script>

<style scoped src="@/css/components/ButtonGroup.css"></style>
