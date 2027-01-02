import { requestDownload } from "@/api/resources.ts";
import { notify } from "@/notify/index.ts";
import { getters, mutations, state } from "@/store/index.ts";
import { isDirectoryItem } from "@/utils/files/files.ts";
import type { DownloadFile } from "@/utils/transfer/downloadManager.ts";

export type DownloadTarget = DownloadFile & { type?: string };

/** The items to download, or their indexes in `state.req.items` */
type DownloadSelection = ReadonlyArray<DownloadTarget | number>;

type ArchiveFormat = "zip" | "tar.gz";

function resolveItems(selection: DownloadSelection): DownloadTarget[] {
  return selection.flatMap((entry) => {
    const item = typeof entry === "number" ? state.req?.items.at(entry) : entry;
    return item ? [item] : [];
  });
}

async function startDownload(
  format: ArchiveFormat | null,
  items: DownloadTarget[],
  hash: string,
  silentChunkedError = false,
): Promise<void> {
  try {
    notify.showSuccessToast("Downloading...");
    await requestDownload(format, items, hash);
  } catch (e) {
    const { name, message } = e instanceof Error ? e : new Error(String(e));
    if (name === "AbortError" || message?.includes("aborted") || message?.includes("cancelled")) {
      return;
    }
    if (silentChunkedError) {
      return;
    }
    notify.showError(`Error downloading: ${message || e}`);
  }
}

/** Downloads a single file right away, anything else after asking for the archive format */
function download(selection: DownloadSelection, hash: string): void {
  const items = resolveItems(selection);
  const first = items[0];
  if (!first) {
    notify.showError("No files selected");
    return;
  }

  // Chunked single-file (large) vs chunked multi-item archive (folder / multi-select)
  const chunkSizeMb = state.user?.fileLoading?.downloadChunkSizeMb || 0;

  if (items.length === 1 && !isDirectoryItem(first)) {
    const isChunked = chunkSizeMb > 0 && !!first.size && first.size >= chunkSizeMb * 1024 * 1024;
    if (isChunked) {
      mutations.showPrompt({ name: "download" });
    }
    void startDownload(null, items, hash, isChunked);
    return;
  }

  mutations.showPrompt({
    name: "download",
    confirm: (format: ArchiveFormat) => {
      mutations.closeTopPrompt();
      void startDownload(format, items, hash, chunkSizeMb > 0);
    },
  });
}

export default function downloadFiles(selection: DownloadSelection): void {
  download(selection, getters.isShare() ? state.shareInfo.hash : "");
}

/** Show the download format prompt and start the in-app download when confirmed */
export function showShareDownloadPrompt(selection: DownloadSelection): void {
  download(selection, state.shareInfo?.hash || "");
}
