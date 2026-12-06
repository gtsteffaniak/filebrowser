<template>
  <Transition name="media-toast">
    <div v-if="toast" class="media-indicator media-toast-indicator">
      <div class="media-indicator-content media-status-indicator-content">
        <i class="material-symbols">{{ toast.icon }}</i>
        <span>{{ toast.message }}</span>
        <span v-if="toast.state" :class="['media-toast-dot', `media-toast-dot--${toast.state}`]"></span>
      </div>
    </div>
  </Transition>
</template>

<script setup lang="ts">
import type { PlayerToast } from "@/composables/player/usePlayerToast.ts";

defineProps<{ toast: PlayerToast | null }>();
</script>
