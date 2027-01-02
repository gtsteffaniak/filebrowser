import { notify } from "@/notify/index.ts";
import type { PinnedItemPatch, PublicShareInfo, Share, SharePayload } from "@/types/shares.ts";
import { getApiPath, getPublicApiPath } from "@/utils/files/url.ts";
import { fetchJSON, fetchURL } from "./utils.ts";

// ============================================================================
// SHARE MANAGEMENT API (permission-based authentication)
// ============================================================================

// List all shares
export async function listShares(): Promise<Share[]> {
  try {
    return await fetchJSON<Share[]>(getApiPath("share/list"));
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error listing shares");
    throw err;
  }
}

// Get the shares of a path
export async function getShares(path: string, source: string): Promise<Share[]> {
  try {
    return await fetchJSON<Share[]>(getApiPath("share", { path, source }));
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error fetching data");
    throw err;
  }
}

// Remove/delete a share
export async function removeShare(hash: string): Promise<void> {
  try {
    await fetchURL(getApiPath("share", { hash }), { method: "DELETE" });
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error deleting share");
    throw err;
  }
}

// Create a new share, or update it when the payload has a hash
export async function createShare(payload: SharePayload): Promise<Share> {
  try {
    return await fetchJSON<Share>(getApiPath("share"), {
      method: "POST",
      body: JSON.stringify(payload),
    });
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error creating share");
    throw err;
  }
}

// Update share path
export async function updateSharePath(hash: string, newPath: string): Promise<Share> {
  try {
    return await fetchJSON<Share>(getApiPath("share"), {
      method: "PATCH",
      body: JSON.stringify({ hash, path: newPath }),
    });
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error updating share path");
    throw err;
  }
}

// ============================================================================
// PUBLIC API ENDPOINTS (hash-based authentication)
// ============================================================================

export async function getShareInfoPublic(hash: string, signal?: AbortSignal): Promise<PublicShareInfo> {
  try {
    const apiPath = getPublicApiPath("share/info", { hash });
    const response = await fetch(apiPath, signal ? { signal } : undefined);
    return response.json();
  } catch (err) {
    if (!(err instanceof Error && err.name === "AbortError")) {
      notify.showError((err instanceof Error && err.message) || "Error getting share info");
    }
    throw err;
  }
}

// PATCH /public/api/share/pinned-items (add by default; ?action=remove to unpin)
export async function patchSharePinnedItem({ hash, path, name, action = "add" }: PinnedItemPatch): Promise<void> {
  const apiPath = getPublicApiPath("share/pinned-items", { hash, action });
  await fetchURL(apiPath, {
    method: "PATCH",
    body: JSON.stringify({ path, name }),
    headers: { "Content-Type": "application/json" },
  });
}
