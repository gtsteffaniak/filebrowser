<template>
  <div class="mdzip-container">
    <div v-if="loadError" class="mdzip-status" role="alert">{{ t("prompts.error") }}</div>
    <div v-else-if="loading" class="mdzip-status" role="status" :aria-label="t('general.loading', { suffix: '' })">
      <LoadingSpinner size="medium" />
    </div>
    <div ref="viewer" class="mdzip-workspace" :aria-busy="loading"></div>
  </div>
</template>

<script setup lang="ts">
import type { MdzipWorkspaceView } from "@mdzip/editor";
import { onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from "vue";
import { resourcesApi } from "@/api/index.js";
import { ensureViewToken, getCachedViewToken, getRequestViewToken, requestViewIdentity } from "@/api/viewToken.js";
import LoadingSpinner from "@/components/ui/feedback/LoadingSpinner.vue";
import { useI18n } from "@/i18n/index.ts";
import { MDZIP_PREVIEW_MAX_BYTES, readMdzipPreview } from "@/utils/preview/mdzip.ts";
import { notify } from "@/notify/index.ts";
import { getters, mutations, state } from "@/store/index.ts";

const { t } = useI18n();
defineOptions({ name: "mdzipViewer", inheritAttrs: false });

const viewer = useTemplateRef<HTMLElement>("viewer");
const loading = ref(true);
const loadError = ref(false);
let workspace: MdzipWorkspaceView | null = null;
let controller: AbortController | null = null;
let generation = 0;

async function loadFile() {
  const currentGeneration = ++generation;
  controller?.abort();
  workspace?.destroy();
  workspace = null;
  viewer.value?.replaceChildren();
  const request = { ...state.req };
  const identity = requestViewIdentity(request);
  const share = getters.isShare()
    ? { path: state.shareInfo.subPath, hash: state.shareInfo.hash }
    : null;
  const abort = new AbortController();
  controller = abort;
  loading.value = true;
  loadError.value = false;
  let view: MdzipWorkspaceView | null = null;
  let opened = false;

  try {
    if ((request.size ?? 0) > MDZIP_PREVIEW_MAX_BYTES) throw new Error("MDZip preview exceeds the archive size budget");
    let token = getRequestViewToken(request) ?? getCachedViewToken(request.source ?? "");
    try {
      token = await ensureViewToken(request.source ?? "");
      if (currentGeneration === generation && requestViewIdentity(state.req) === identity) {
        mutations.setRequestViewToken(token);
      }
    } catch {
      // An existing grant may still be valid when refreshing it fails.
    }
    if (currentGeneration !== generation) return;
    const url = resourcesApi.getViewURL(request.source, request.path, token, share, false, request.type || request.name);
    if (!url) throw new Error("No view grant for MDZip preview");
    const response = await fetch(url, { signal: abort.signal, credentials: "same-origin" });
    if (!response.ok) throw new Error("Could not load MDZip preview");
    const bytes = await readMdzipPreview(response);
    const { MdzipWorkspaceView: WorkspaceView } = await import("@mdzip/editor");
    if (currentGeneration !== generation || !viewer.value) return;

    // Give each load its own host: a stale async open must never replace a newer file.
    const host = document.createElement("div");
    host.style.height = "100%";
    viewer.value.replaceChildren(host);
    view = new WorkspaceView(host, {
      controls: {
        preset: "viewer",
        colorScheme: false,
        layout: { source: false, split: false, preview: true },
      },
      navigationButtonActive: !getters.isMobile(),
      initialLayout: "preview",
      initialColorScheme: getters.isDarkMode() ? "dark" : "light",
      onFailed() {
        if (currentGeneration !== generation) return;
        if (!opened) loadError.value = true;
        else notify.showErrorToast(t("prompts.error"));
      },
      externalLinks: { target: "_blank", rel: "noopener noreferrer" },
      onLinkActivated(event) {
        // Missing or out-of-archive relative links must not navigate the SPA.
        if (event.kind === "relative") event.preventDefault();
      },
    });
    workspace = view;
    await view.open(bytes, { fileName: request.name ?? "document.mdz", sourceFormat: "mdz", mode: "read-only" });
    opened = true;
    // The library cannot cancel open(); release any workspace it creates after navigation.
    if (currentGeneration !== generation || loadError.value) {
      view.destroy();
      if (workspace === view) workspace = null;
      return;
    }
    view.setColorScheme(getters.isDarkMode() ? "dark" : "light");
  } catch {
    if (currentGeneration !== generation) return;
    view?.destroy();
    workspace = null;
    viewer.value?.replaceChildren();
    loadError.value = true;
  } finally {
    if (currentGeneration === generation) loading.value = false;
  }
}

onMounted(loadFile);
watch(() => requestViewIdentity(state.req), loadFile);
watch(() => getters.isDarkMode(), (dark) => workspace?.setColorScheme(dark ? "dark" : "light"));
onBeforeUnmount(() => {
  ++generation;
  controller?.abort();
  workspace?.destroy();
  workspace = null;
});
</script>

<style scoped>
.mdzip-container {
  position: absolute;
  inset: var(--header-height) 0 0;
  width: 100%;
  min-width: 0;
  overflow: hidden;
  background: var(--background);
}

.mdzip-workspace {
  height: 100%;
  width: 100%;
  min-width: 0;
}

.mdzip-status {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  z-index: 1;
  background: var(--background);
  color: var(--textSecondary);
}
</style>
