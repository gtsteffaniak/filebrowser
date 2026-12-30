<template>
  <transition-group name="toast" tag="div" class="toast-container">
    <div
      v-for="toast in toasts"
      :key="toast.id"
      :class="['toast', `toast--${toast.type}`]"
    >
      <i v-if="toast.icon" :class="getIconClass(toast.icon)">{{ toast.icon }}</i>
      <span class="toast-message">{{ toast.message }}</span>
    </div>
  </transition-group>
</template>

<script>
import { getIconClass } from "@/utils/ui/material-symbols.ts";

export default {
  name: "Toast",
  props: {
    toasts: {
      type: Array,
      default: () => [],
    },
  },
  methods: {
    getIconClass,
  },
};
</script>

<style src="@/css/components/Toast.css"></style>
