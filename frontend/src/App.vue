<template>
  <router-view></router-view>
</template>

<script setup lang="ts">
import { onMounted } from "vue";
import { mutations } from "@/store/index.ts";
import { scheduleFullIcons } from "@/utils/ui/loadFullIcons.js";

mutations.setLoading("main-app", true);

onMounted(async () => {
  if (document.fonts?.load) {
    try {
      await document.fonts.load("24px 'Material Symbols Core'");
    } catch {
      // Core icons still render once the preloaded font finishes loading.
    }
  }

  mutations.setLoading("main-app", false);
  document.querySelector("body > .loader")?.remove();
  scheduleFullIcons();
});
</script>
