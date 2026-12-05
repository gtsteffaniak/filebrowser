<template>
  <div :class="['playback-toast', toastVisible ? 'visible' : '']">
    <i class="material-symbols">{{ toastIcon }}</i>
    <span>{{ toastMessage }}</span>
    <span v-if="toastLoopState" :class="['status-indicator', toastLoopState === 'on' ? 'status-on' : 'status-off']"></span>
  </div>
  <div v-if="speedToastVisible" class="playback-toast visible">
    <i class="material-symbols">speed</i>
    <span>{{ speedToastMessage }}</span>
  </div>
</template>

<script setup lang="ts">
defineProps<{
  toastVisible: boolean;
  toastIcon: string;
  toastMessage: string;
  toastLoopState?: "on" | "off";
  speedToastVisible: boolean;
  speedToastMessage: string;
}>();
</script>

<style scoped>
.playback-toast {
  position: fixed;
  bottom: 50px;
  left: 50%;
  transform: translateX(-50%);
  background: rgb(0 0 0 / 80%);
  color: white;
  padding: 15px 25px;
  border-radius: 8px;
  font-size: 1.1rem;
  display: flex;
  align-items: center;
  gap: 10px;
  z-index: 10000;
  pointer-events: none;
  user-select: none;
  opacity: 0;
  transition: opacity 0.3s ease;
  box-shadow: 0 4px 12px rgb(0 0 0 / 30%);
}

.playback-toast.visible {
  opacity: 1;
}

.playback-toast .material-symbols {
  font-size: 24px;
  color: white;
  width: 24px;
  height: 24px;
  display: flex;
  align-items: center;
  justify-content: center;
}

.status-indicator {
  display: inline-block;
  width: 12px;
  height: 12px;
  border-radius: 50%;
  margin-left: 10px;
}

.status-on {
  background: #4caf50;
}

.status-off {
  background: #f44336;
}
</style>
