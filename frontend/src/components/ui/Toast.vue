<template>
  <transition-group name="toast" tag="div" class="toast-container">
    <div
      v-for="toast in toasts"
      :key="toast.id"
      :class="['toast', `toast--${toast.type}`]"
    >
      <i v-if="toast.icon" class="material-symbols">{{ toast.icon }}</i>
      <span class="toast-message">{{ toast.message }}</span>
    </div>
  </transition-group>
</template>

<script setup lang="ts">
import type { Toast } from "@/notify/message.ts";

const { toasts = [] } = defineProps<{ toasts?: Toast[] }>();
</script>

<style src="@/css/components/Toast.css"></style>
