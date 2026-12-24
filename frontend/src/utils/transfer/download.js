import { resourcesApi } from "@/api/index.js";
import { notify } from "@/notify/index.ts";
import { getters, mutations, state } from "@/store/index.ts";
import { isDirectoryItem } from "@/utils/files/files.js";

function isSingleFileItem(items) {
  return items.length === 1 && !isDirectoryItem(items[0]);
}

export default function downloadFiles(items) {
  downloadSelection(items, getters.isShare() ? state.shareInfo.hash : "");
}

export function showShareDownloadPrompt(items) {
  downloadSelection(items, state.shareInfo?.hash || "");
}

function downloadSelection(items, shareHash) {
  if (items.length === 0) {
    notify.showError("No files selected");
    return;
  }
  const files = items.map((item) => {
    const file = typeof item === "number" ? state.req.items.at(item) : item;
    const { name, path, source, size, type, isDir } = file;
    return { name, path, source, size, type, isDir };
  });
  const chunkSize = (state.user?.fileLoading?.downloadChunkSizeMb || 0) * 1024 * 1024;
  if (isSingleFileItem(files)) {
    const chunked = chunkSize > 0 && files[0].size >= chunkSize;
    if (chunked) mutations.showPrompt({ name: "download" });
    void startDownload(null, files, shareHash, { silentChunkedError: chunked });
    return;
  }

  mutations.showPrompt({
    name: "download",
    props: { files, shareHash },
    confirm: (format) => {
      mutations.closeTopPrompt();
      void startDownload(format, files, shareHash, { silentChunkedError: chunkSize > 0 });
    },
  });
}

async function startDownload(config, files, hash = "", options = {}) {
  try {
    notify.showSuccessToast("Downloading...");
    await resourcesApi.download(config, files, hash);
  } catch (e) {
    if (e?.name === "AbortError" || e?.message?.includes("aborted") || e?.message?.includes("cancelled")) {
      return;
    }
    if (options.silentChunkedError) {
      return;
    }
    notify.showError(`Error downloading: ${e.message || e}`);
  }
}
