import { invalidateDirMetadataItem } from "@/utils/cache/metadataCache.ts";
import { getApiPath } from "@/utils/files/url.js";
import { fetchJSON, HttpError } from "./utils.ts";

export interface TrashItem {
  id: string;
  name: string;
  /** Original path, relative to the user's scope */
  path: string;
  isDir: boolean;
  size: number;
  deletedAt: string;
  deletedBy?: string;
}

export interface TrashList {
  items: TrashItem[];
  /** 0 when items are kept until the trash is emptied */
  retentionDays: number;
}

export interface TrashFailure {
  id: string;
  path?: string;
  code?: "parentMissing" | "exists";
  message: string;
}

export interface TrashResult {
  succeeded: string[];
  failed: TrashFailure[];
}

// Failed requests carry the server's JSON error as their message
async function request<T>(...args: Parameters<typeof fetchJSON>): Promise<T> {
  try {
    return await fetchJSON<T>(...args);
  } catch (e) {
    if (e instanceof HttpError) {
      let message: string | undefined;
      try {
        message = (JSON.parse(e.message) as { message?: string } | null)?.message;
      } catch {
        // Not JSON, keep the original message
      }
      throw message ? new HttpError(message, e.status) : e;
    }
    throw e;
  }
}

// GET /api/trash
export function list(source: string): Promise<TrashList> {
  return request(getApiPath("trash", { source }));
}

// POST /api/trash/restore
export async function restore(source: string, items: TrashItem[], createParents = false): Promise<TrashResult> {
  const result = await request<TrashResult>(getApiPath("trash/restore"), {
    method: "POST",
    body: JSON.stringify({ source, ids: items.map((item) => item.id), createParents }),
  });
  for (const item of items) {
    invalidateDirMetadataItem({ source }, item.path);
  }
  return result;
}

// DELETE /api/trash
export function remove(source: string, ids: string[]): Promise<TrashResult> {
  return request(getApiPath("trash"), { method: "DELETE", body: JSON.stringify({ source, ids }) });
}

// DELETE /api/trash
export function empty(source: string): Promise<TrashResult> {
  return request(getApiPath("trash"), { method: "DELETE", body: JSON.stringify({ source, all: true }) });
}
