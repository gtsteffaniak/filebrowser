<template>
  <section class="source-folders">
    <h2>{{ t("general.sources") }}</h2>
    <p v-if="failed" role="alert">{{ t("errors.failedToConnectToServer") }}</p>
    <nav v-else-if="folders?.length" :aria-label="t('general.sources')">
      <router-link v-for="name in folders" :key="name" class="card"
        :to="`/files/${encodeURIComponent(name)}/`">
        <i class="material-symbols" aria-hidden="true">folder</i>
        <span>{{ name }}</span>
      </router-link>
    </nav>
    <p v-else-if="folders">{{ t("files.lonely") }}</p>
    <p v-else role="status">{{ t("general.loading", { suffix: "..." }) }}</p>
  </section>
</template>

<script setup lang="ts">
import { onBeforeUnmount, ref } from "vue";
import { fetchJSON } from "@/api/utils.ts";
import { useI18n } from "@/i18n/index.ts";
import { mutations } from "@/store/index.ts";
import { getApiPath } from "@/utils/files/url.js";

const { t } = useI18n();

// A share visited earlier must not keep its enforced theme on this page.
mutations.clearShareData();

const folders = ref<string[]>();
const failed = ref(false);
const controller = new AbortController();
const { signal } = controller;
onBeforeUnmount(() => controller.abort());
fetchJSON<string[]>(getApiPath("source-folders"), { signal })
  .then((names) => {
    if (!signal.aborted) folders.value = names;
  })
  .catch(() => {
    if (!signal.aborted) failed.value = true;
  });
</script>

<style scoped>
.source-folders {
  padding: 1.5rem;
}
nav {
  display: grid;
  gap: 1rem;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 14rem), 1fr));
}
nav a {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  padding: 1rem;
  margin: 0;
  color: inherit;
  overflow-wrap: anywhere;
  text-decoration: none;
}
nav a:hover, nav a:focus-visible {
  outline: 2px solid var(--primaryColor);
}
i {
  color: var(--primaryColor);
  font-size: 2rem;
}
</style>
