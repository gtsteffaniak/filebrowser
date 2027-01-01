import { notify } from "@/notify/index.ts";
import type { FolderQuota, QuotaCreateBody, QuotaUpdateBody } from "@/types/quota.ts";
import { getApiPath } from "@/utils/files/url.ts";
import { fetchJSON, fetchURL, type HttpError } from "./utils.ts";

export async function getQuota(source: string, path?: string, username?: string): Promise<FolderQuota[]> {
  try {
    return await fetchJSON<FolderQuota[]>(getApiPath("quotas", { source, path, username }));
  } catch (err) {
    if ((err as HttpError).status !== 404) {
      notify.showError((err as Error).message || "Error fetching quota");
    }
    throw err;
  }
}

export async function createQuota(body: QuotaCreateBody): Promise<FolderQuota[]> {
  try {
    return await fetchJSON<FolderQuota[]>(getApiPath("quotas"), {
      method: "POST",
      body: JSON.stringify(body),
    });
  } catch (err) {
    notify.showError((err as Error).message || "Error creating quota");
    throw err;
  }
}

export async function updateQuota(
  source: string,
  path: string,
  body: QuotaUpdateBody,
  username?: string,
): Promise<FolderQuota[]> {
  try {
    return await fetchJSON<FolderQuota[]>(getApiPath("quotas", { source, path, username }), {
      method: "PATCH",
      body: JSON.stringify({ source, path, ...body }),
    });
  } catch (err) {
    notify.showError((err as Error).message || "Error updating quota");
    throw err;
  }
}

export async function deleteQuota(source: string, path: string, username?: string): Promise<void> {
  try {
    await fetchURL(getApiPath("quotas", { source, path, username }), { method: "DELETE" });
  } catch (err) {
    notify.showError((err as Error).message || "Error deleting quota");
    throw err;
  }
}
