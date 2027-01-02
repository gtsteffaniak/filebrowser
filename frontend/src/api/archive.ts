import { notify } from "@/notify/index.ts";
import type {
  ArchiveResult,
  CreateArchiveOptions,
  EncodingPreview,
  UnarchiveOptions,
  UnarchiveResult,
} from "@/types/archive.ts";
import { getApiPath } from "@/utils/files/url.ts";
import { invalidateDirMetadataItem, markDirMetadataItemChanged } from "@/utils/cache/metadataCache.ts";
import { fetchURL } from "./utils.ts";

// POST /api/resources/archive
export async function createArchive(opts: CreateArchiveOptions): Promise<ArchiveResult> {
  const { fromSource, toSource, paths, destination, format, compression, deleteAfter } = opts;
  if (!fromSource || !Array.isArray(paths) || paths.length === 0 || !destination) {
    throw new Error("fromSource, paths, and destination are required");
  }
  const body = {
    fromSource,
    paths,
    destination,
    ...(toSource && toSource !== fromSource && { toSource }),
    ...(format && { format }),
    ...(compression !== undefined && compression !== null && { compression }),
    ...(deleteAfter && { deleteAfter: true }),
  };
  try {
    const apiPath = getApiPath("resources/archive");
    const response = await fetchURL(apiPath, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
    markDirMetadataItemChanged({ source: toSource || fromSource }, destination);
    if (deleteAfter) {
      for (const p of paths) {
        invalidateDirMetadataItem({ source: fromSource }, p);
      }
    }
    return response.json();
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error creating archive");
    throw err;
  }
}

// POST /api/resources/unarchive
export function unarchive(opts: UnarchiveOptions & { preview: true }): Promise<EncodingPreview>;
export function unarchive(opts: UnarchiveOptions): Promise<UnarchiveResult>;
export async function unarchive(opts: UnarchiveOptions): Promise<EncodingPreview | UnarchiveResult> {
  const { fromSource, toSource, path, destination, deleteAfter, filenameEncoding, preview } = opts;
  if (!fromSource || !path || !destination) {
    throw new Error("fromSource, path, and destination are required");
  }
  const body = {
    fromSource,
    ...(toSource && toSource !== fromSource && { toSource }),
    path,
    destination,
    ...(filenameEncoding && { filenameEncoding }),
    ...(preview && { preview: true }),
    ...(!preview && deleteAfter && { deleteAfter: true }),
  };
  try {
    const apiPath = getApiPath("resources/unarchive");
    const response = await fetchURL(apiPath, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
    if (!preview) {
      invalidateDirMetadataItem({ source: toSource || fromSource }, destination);
      if (deleteAfter) {
        invalidateDirMetadataItem({ source: fromSource }, path);
      }
    }
    return response.json();
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error extracting archive");
    throw err;
  }
}
