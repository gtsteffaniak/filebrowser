import { getDownloadURLPublic, getDownloadURL } from "@/api/resources.ts";
import { notify } from "@/notify/index.ts";
import { getters, state } from "@/store/index.ts";

export interface ShareableItem {
  path?: string;
  name?: string;
  source?: string;
  type?: string;
}

export function canNativeShare(): boolean {
  return (
    typeof navigator !== "undefined" &&
    typeof navigator.share === "function" &&
    window.isSecureContext
  );
}

/**
 * Checks whether the OS/browser share sheet can accept the given File.
 * navigator.canShare({ files }) validates the specific file being shared
 * (name, MIME type, size).
 */
function canShareFile(file: File): boolean {
  if (typeof navigator.canShare !== "function") {
    return false;
  }
  try {
    return navigator.canShare({ files: [file] });
  } catch {
    return false;
  }
}

function buildDownloadUrl(item: ShareableItem): string {
  if (getters.isShare()) {
    return getDownloadURLPublic(state.shareInfo, [item.path ?? ""], false);
  }
  const source = item.source || state.req?.source;
  return getDownloadURL(source ?? "", item.path ?? "", false, false);
}

/** Share a single file via the Web Share API (OS share sheet) */
export async function nativeShareFile(item: ShareableItem): Promise<void> {
  if (!canNativeShare()) {
    notify.showError("Sharing is not supported on this device");
    return;
  }

  const filename = item.name || item.path?.split("/").pop() || "file";
  const url = buildDownloadUrl(item);

  try {
    // Only attempt to share the file's actual bytes if navigator.canShare exists at all.
    if (typeof navigator.canShare === "function") {
      const response = await fetch(url, { credentials: "same-origin" });
      if (!response.ok) {
        const detail = response.statusText ? ` (${response.statusText})` : "";
        throw new Error(`Download failed (${response.status}${detail})`);
      }

      const blob = await response.blob();
      const type = blob.type || item.type || "application/octet-stream";
      const file = new File([blob], filename, { type });

      if (canShareFile(file)) {
        await navigator.share({ files: [file], title: filename });
        return;
      }
    }
    await navigator.share({ url, title: filename });
  } catch (e) {
    const error = e instanceof Error || e instanceof DOMException ? e : null;
    if (error?.name === "AbortError") {
      return;
    }
    notify.showError(error?.message || "Failed to share file");
  }
}
