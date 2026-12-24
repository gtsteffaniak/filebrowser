import { resourcesApi } from "@/api/index.js";
import type { ListingResponse } from "@/types/files.ts";
import { isDirectoryItem } from "@/utils/files/files.js";
import type { DownloadFile, DownloadItem, DownloadManager } from "@/utils/transfer/downloadManager.ts";

type ConfirmReplace = (name: string) => boolean;

/** Chromium's File System Access entry point, which TypeScript's DOM library does not declare. */
type FolderPickerWindow = Window & {
  showDirectoryPicker?: (options: { mode: "readwrite" }) => Promise<FileSystemDirectoryHandle>;
};

export function canPickFolder(): boolean {
  return window.isSecureContext && typeof (window as FolderPickerWindow).showDirectoryPicker === "function";
}

function fileName(file: DownloadFile): string {
  return file.name || file.path?.split("/").filter(Boolean).pop() || "download";
}

export function downloadInBrowser(files: DownloadFile[], hash: string): { name: string; href: string }[] {
  return files.map((file) => {
    const link = document.createElement("a");
    link.href = resourcesApi.directDownloadURL(file, hash);
    link.download = fileName(file);
    link.click();
    return { name: link.download, href: link.href };
  });
}

async function findFile(directory: FileSystemDirectoryHandle, name: string): Promise<FileSystemFileHandle | undefined> {
  try {
    return await directory.getFileHandle(name);
  } catch (error) {
    if (error instanceof DOMException && error.name === "NotFoundError") return undefined;
    throw error;
  }
}

/** Removes the empty file that an unfinished download leaves behind, but never one that has content. */
async function removeEmptyFile(
  directory: FileSystemDirectoryHandle,
  handle: FileSystemFileHandle,
): Promise<void> {
  try {
    if ((await handle.getFile()).size === 0) await directory.removeEntry(handle.name);
  } catch {
    // The download error matters more to the user than a leftover file.
  }
}

async function saveFile(
  directory: FileSystemDirectoryHandle,
  item: DownloadItem,
  signal: AbortSignal,
  confirmReplace: ConfirmReplace,
): Promise<boolean> {
  const name = fileName(item.file);
  let handle = await findFile(directory, name);
  signal.throwIfAborted();
  if (handle && !confirmReplace(item.name)) return false;

  const response = await resourcesApi.fetchDirectDownload(item.file, item.shareHash, signal);
  signal.throwIfAborted();
  if (!response.body) throw new Error(response.statusText || String(response.status));
  const length = Number(response.headers.get("Content-Length"));
  if (length > 0) item.size = length;
  let created = false;
  if (!handle) {
    // The file may have been created by something else during the request.
    const appeared = await findFile(directory, name);
    signal.throwIfAborted();
    if (appeared && !confirmReplace(item.name)) {
      await response.body.cancel();
      return false;
    }
    handle = await directory.getFileHandle(name, { create: true });
    created = !appeared;
  }
  const progress = new TransformStream<Uint8Array<ArrayBuffer>, Uint8Array<ArrayBuffer>>({
    transform(chunk, controller) {
      item.loaded += chunk.byteLength;
      item.progress = item.size ? (100 * item.loaded) / item.size : 0;
      controller.enqueue(chunk);
    },
  });
  try {
    signal.throwIfAborted();
    const writable = await handle.createWritable();
    await response.body.pipeThrough(progress).pipeTo(writable, { signal });
  } catch (error) {
    if (created) await removeEmptyFile(directory, handle);
    throw error;
  }
  return true;
}

export async function downloadToFolder(
  files: DownloadFile[],
  hash: string,
  manager: DownloadManager,
  lifetime: AbortSignal,
  confirmReplace: ConfirmReplace,
): Promise<void> {
  const root = await (window as FolderPickerWindow).showDirectoryPicker?.({ mode: "readwrite" });
  if (!root || lifetime.aborted) return;

  // Serialize writes, including retries, so conflicting names are checked in order.
  let tail = Promise.resolve();
  function enqueue(file: DownloadFile, directory: FileSystemDirectoryHandle, prefix: string) {
    const id = manager.add(file, hash);
    const added = manager.findById(id);
    if (!added) return;
    const item: DownloadItem = added;
    const name = fileName(file);
    item.name = prefix + name;
    function schedule() {
      item.status = "pending";
      item.loaded = item.progress = 0;
      const abortController = new AbortController();
      item.abortController = abortController;
      const { signal } = abortController;
      tail = tail.then(async () => {
        if (signal.aborted || lifetime.aborted) return;
        item.status = "downloading";
        try {
          if (isDirectoryItem(file)) {
            // Linked directories may lead back to an ancestor under a different path.
            if (prefix.split("/").length > 128) throw new Error("Folder nesting is too deep");
            const listing: ListingResponse = hash
              ? await resourcesApi.fetchFilesPublic(file.path ?? "", hash, "", false, false, true, signal)
              : await resourcesApi.fetchFiles(file.source, file.path, false, false, true, signal);
            signal.throwIfAborted();
            if (!Array.isArray(listing.items)) throw new Error("Invalid folder listing");
            const target = file.path === "/" ? directory
              : await directory.getDirectoryHandle(name, { create: true });
            signal.throwIfAborted();
            const childPrefix = file.path === "/" ? prefix : `${item.name}/`;
            for (const child of listing.items) enqueue(child, target, childPrefix);
            if (listing.items.length) {
              manager.remove(id);
              return;
            }
          } else if (!(await saveFile(directory, item, signal, confirmReplace))) {
            manager.remove(id);
            return;
          }
          item.retryDirect = undefined;
          item.status = "completed";
          item.progress = 100;
        } catch (error) {
          if (signal.aborted) return;
          abortController.abort();
          item.errorDetails = (error instanceof Error && error.message) || String(error);
          item.status = "error";
          item.retryDirect = () => {
            if (item.status === "error" && !lifetime.aborted) schedule();
          };
        }
      });
    }
    schedule();
  }
  for (const file of files) enqueue(file, root, "");
}
