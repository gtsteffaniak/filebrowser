<template>
  <div v-if="links.length" class="card-content download-list">
    <p>{{ t("prompts.directLinks") }}</p>
    <a v-for="link in links" :key="link.href" :href="link.href" :download="link.name">{{ link.name }}</a>
  </div>
  <div v-else-if="!hasDownloads && files.length" class="card-content">
    <p>{{ t("prompts.downloadMessage") }}</p>

    <template v-if="folderPicker">
      <button type="button" class="button button--block" :disabled="picking" @click="folderNotice?.showModal()">
        <span>{{ t("prompts.directDownload") }}</span>
        <em>{{ t("prompts.recommended") }}</em>
      </button>
      <dialog ref="folderNotice" class="folder-notice" :aria-label="t('prompts.directDownload')" @keydown.stop>
        <p>{{ t("prompts.directFolder") }}</p>
        <div class="folder-actions">
          <button type="button" class="button button--flat" @click="folderNotice?.close()">
            {{ t("general.cancel") }}
          </button>
          <button type="button" class="button" autofocus @click="confirmFolder">
            {{ t("general.ok") }}
          </button>
        </div>
      </dialog>
    </template>
    <template v-if="separateFiles">
      <button
        type="button"
        class="button button--block"
        :disabled="picking"
        @click="startDirect(false)"
      >
        <span>{{ t("prompts.downloadSeparately") }}</span>
        <em v-if="!folderPicker">{{ t("prompts.recommended") }}</em>
      </button>
    </template>
    <button
      type="button"
      v-for="(ext, format) in formats"
      :key="format"
      class="button button--block"
      :aria-label="`Download as ${format}`"
      :disabled="picking"
      @click="handleFormatSelect(format)"
      v-focus
    >
      {{ ext }}
    </button>
  </div>
  <div v-if="!hasDownloads && !files.length" class="card-content lonely-message">
    <span>{{ t("files.lonely") }}</span>
  </div>
  <div v-if="hasDownloads" class="card-content">
    <div ref="list" class="download-list">
      <div data-virtual-group="downloads" :style="virtual.group('downloads').style">
        <div
          v-for="{ download, index } in virtual.group('downloads').items"
          :key="download.id"
          class="download-item-wrapper"
          :class="{ 'has-error': download.status === 'error' }"
          :data-index="index"
        >
          <div class="download-item">
            <i class="material-symbols file-icon">insert_drive_file</i>
            <div class="file-info">
              <p class="file-name">{{ download.name }}</p>
              <ProgressBar
                :val="download.status === 'completed'
                  ? t('prompts.completed')
                  : download.status === 'error'
                    ? t('prompts.error')
                    : download.loaded
                "
                :unit="download.status === 'completed' || download.status === 'error' ? '' : 'bytes'"
                :max="download.size"
                :status="download.status"
                text-position="inside"
                size="20">
              </ProgressBar>
            </div>
            <div class="file-actions">
              <button
                type="button"
                v-if="download.status === 'error'"
                @click="retryDownload(download.id)"
                class="action"
                :aria-label="t('general.retry')" :title="t('general.retry')"
              >
                <i class="material-symbols">replay</i>
              </button>
              <button
                type="button"
                @click="downloadManager.cancel(download.id)"
                class="action" :aria-label="t('general.cancel')"
                :title="t('general.cancel')"
              >
                <i class="material-symbols">close</i>
              </button>
            </div>
          </div>
          <div v-if="download.status === 'error'" class="error-banner" role="alert">
            {{ formatDownloadError(download) }}
          </div>
        </div>
      </div>
    </div>
  </div>
  <div class="card-actions">
    <div v-if="hasDownloads" class="spacer"></div>
    <button
      type="button"
      v-if="hasDownloads && hasClearable"
      @click="downloadManager.clearCompleted()"
      class="button button--flat"
      :disabled="!hasClearable"
      :aria-label="t('buttons.clearCompleted')" :title="t('buttons.clearCompleted')"
    >
      {{ t("buttons.clearCompleted") }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, onBeforeUnmount, useTemplateRef, watch } from "vue";
import { useI18n } from "@/i18n/index.ts";
import { state } from "@/store/index.ts";
import { notify } from "@/notify/index.ts";
import { canPickFolder, downloadInBrowser, downloadToFolder } from "@/utils/transfer/directDownload.ts";
import { isDirectoryItem } from "@/utils/files/files.js";
import { DownloadManager, downloadManager as sharedManager } from "@/utils/transfer/downloadManager.ts";
import type { DownloadFile, DownloadItem } from "@/utils/transfer/downloadManager.ts";
import { resourcesApi } from "@/api/index.js";
import ProgressBar from "@/components/ui/feedback/ProgressBar.vue";
import { findScrollParents, useListingVirtualization } from "@/composables/listing/useListingVirtualization.ts";

const props = withDefaults(
  defineProps<{
    files?: DownloadFile[];
    shareHash?: string;
    promptId?: string | number | null;
  }>(),
  { promptId: null, files: () => [], shareHash: "" },
);

defineOptions({ name: "download" });

const { t } = useI18n();

const downloadManager = props.files.length ? new DownloadManager() : sharedManager;
const lifetime = new AbortController();
const picking = ref(false);
const folderNotice = useTemplateRef<HTMLDialogElement>("folderNotice");
// Direct downloads send one request per file, so a share's download limit could run
// out partway through the selection. An archive sends one request for all of it.
const directAllowed = !(props.shareHash && state.shareInfo?.downloadsLimited);
const folderPicker = directAllowed && canPickFolder();
const separateFiles = computed(() => directAllowed && !props.files.some(isDirectoryItem));
const links = ref<{ name: string; href: string }[]>([]);

function confirmFolder() {
  folderNotice.value?.close();
  void startDirect(true);
}

async function startDirect(useFolder: boolean) {
  if (picking.value) return;
  picking.value = true;
  try {
    if (!useFolder) {
      links.value = downloadInBrowser(props.files, props.shareHash);
      return;
    }
    await downloadToFolder(props.files, props.shareHash, downloadManager, lifetime.signal,
      (name: string) => window.confirm(t("prompts.directReplace", { name })));
  } catch (error) {
    if (!lifetime.signal.aborted && !(error instanceof DOMException && error.name === "AbortError")) {
      notify.showError(`${t("notifications.downloadFailedTitle")}: ${String(error)}`);
    }
  } finally {
    picking.value = false;
  }
}

const vFocus = {
  mounted: (el: HTMLElement) => {
    setTimeout(() => el.focus(), 100);
  },
};

const formats = { zip: "zip", targz: "tar.gz" } as const;

const list = useTemplateRef<HTMLElement>("list");
const currentPrompt = computed(() => state.prompts.find((prompt) => prompt.id === props.promptId));
const downloads = computed(() => downloadManager.queue);
const hasDownloads = computed(() => downloads.value.length > 0);
const hasClearable = computed(() =>
  downloads.value.some(
    (download) => download.status === "completed" || download.status === "cancelled",
  ),
);

const virtual = useListingVirtualization<{ download: DownloadItem; index: number }>({
  container: list,
  groups: () => [
    {
      key: "downloads",
      count: downloads.value.length,
      at: (index) => ({ download: downloads.value[index] as DownloadItem, index }),
    },
  ],
  columnsHint: () => 1,
  scroller: (container) => findScrollParents(container, true),
  itemClass: "download-item-wrapper",
  minItems: 10,
});

watch(
  () => downloads.value.map((download) => download.status).join(),
  () => void virtual.refresh(),
);

onBeforeUnmount(() => {
  lifetime.abort();
  downloadManager.reset();
});

function formatDownloadError(download: DownloadItem): string {
  if (download.status !== "error") {
    return "";
  }
  const detail = download.errorDetails ? String(download.errorDetails) : t("prompts.error");
  return download.retryDirect ? detail : t("prompts.downloadFailed", { message: detail });
}

function handleFormatSelect(format: string) {
  const confirm = currentPrompt.value?.confirm as ((format: string) => unknown) | undefined;
  if (typeof confirm === "function") {
    confirm(format);
  }
}

async function retryDownload(id: number) {
  const download = downloadManager.findById(id);
  if (!download) return;
  if (download.retryDirect) {
    download.retryDirect();
    return;
  }
  downloadManager.remove(id);
  try {
    if (
      download.archiveFormat !== null &&
      download.archiveFormat !== undefined &&
      Array.isArray(download.archiveFiles) &&
      download.archiveFiles.length > 0
    ) {
      await resourcesApi.download(download.archiveFormat, download.archiveFiles, download.shareHash || "");
    } else {
      await resourcesApi.download(null, [download.file], download.shareHash);
    }
  } catch (err) {
    console.error("Retry download failed:", err);
  }
}
</script>

<style scoped>
.button--block:has(em) {
  display: grid;
  grid-template-columns: 1fr auto 1fr;
}

.button--block span {
  grid-column: 2;
}

.button--block em {
  justify-self: end;
  margin-inline-start: 0.55em;
  font-size: 0.85em;
  font-weight: 400;
  font-style: italic;
}

.folder-notice {
  margin: auto;
  padding: 1.25rem;
  max-width: min(26rem, 85vw);
  border: 0;
  border-radius: 0.5rem;
  background: var(--surfacePrimary, Canvas);
  color: var(--textPrimary);
}

.folder-actions {
  margin-top: 1rem;
  display: flex;
  justify-content: flex-end;
  gap: 0.5rem;
}

.folder-notice::backdrop {
  background: rgb(0 0 0 / 45%);
}

.download-list {
  overflow-y: auto;
  padding-right: 0.5em;
  flex-grow: 1;
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.download-item-wrapper {
  margin-bottom: 0.5rem;
}

.download-item-wrapper.has-error {
  border-left: 3px solid var(--errorColor, #f44336);
  padding-left: 0.5rem;
}

.error-banner {
  margin-top: 0.5rem;
  padding: 0.5rem;
  background: var(--errorBackground, rgb(244 67 54 / 10%));
  color: var(--errorColor, #f44336);
  border-radius: 4px;
  font-size: 0.875rem;
  overflow-wrap: break-word;
}

.download-item {
  display: flex;
  align-items: center;
  padding: 0.5em 0;
}

.file-icon {
  margin-right: 0.5em;
  color: #999;
}

.file-info {
  flex-grow: 1;
}

.file-name {
  margin: 0;
  font-size: 0.9em;
  overflow-wrap: anywhere;
}

.file-actions .action {
  background: none;
  border: none;
  cursor: pointer;
  padding: 0.2em;
}

.file-actions .action i {
  font-size: 1.2em;
}

.spacer {
  flex-grow: 1;
}

.lonely-message {
  display: flex;
  justify-content: center;
  align-items: center;
  min-height: 100px;
  text-align: center;
}
</style>
