import type { FileListItem, ListingResponse } from "./files.ts";
import type { SubtitleTrack, MediaMetadata } from "./media.ts";

/** A listing item from the API */
export interface ResourceItem extends FileListItem {
  size: number;
  type: string;
}

/** GET /api/resources: a file, or a directory with its listing in `items` */
export interface ResourceResponse extends ListingResponse {
  name: string;
  type: string;
  path: string;
  source: string;
  size: number;
  modified?: string;
  created?: string;
  hasPreview?: boolean;
  isShared?: boolean;
  hidden?: boolean;
  content?: string;
  subtitles?: SubtitleTrack[];
  metadata?: MediaMetadata;
  checksums?: Record<string, string>;
  token?: string;
  hash?: string;
  onlyOfficeId?: string;
  viewToken?: string;
  /** Filled in by adjustedData for directories */
  items?: ResourceItem[];
}

export interface DirectoryEntry {
  size: number;
  type: string;
}

export type PreviewSize = "small" | "large" | "original";

/** The part of the share info needed to build public URLs */
export interface ShareReference {
  hash: string;
  path?: string;
}

/** from backend web.BulkDeleteItem */
export interface BulkDeleteItem {
  source?: string;
  path: string;
}

export interface BulkDeleteResult {
  source: string;
  path: string;
  message?: string;
}

export interface BulkDeleteResponse {
  succeeded: BulkDeleteResult[];
  failed: BulkDeleteResult[];
}

export type MoveCopyAction = "copy" | "move" | "rename";

export interface MoveCopyItem {
  fromSource?: string;
  from: string;
  toSource?: string;
  to: string;
  isDir?: boolean;
}

/** from backend web.MoveCopyItem */
export interface MoveCopyResult {
  fromSource?: string;
  fromPath?: string;
  toSource?: string;
  toPath?: string;
  message?: string;
}

export interface MoveCopyResponse {
  succeeded: MoveCopyResult[];
  failed: MoveCopyResult[];
}

/** JSON body of a failed request */
export interface ApiErrorBody<Result = never> {
  message?: string;
  code?: string;
  succeeded?: Result[];
  failed?: Result[];
}

/** Request headers of an upload */
export type UploadHeaders = Record<string, string | number>;

/** A pending upload, resolving to the response text */
export type UploadRequest = Promise<string> & {
  xhr?: XMLHttpRequest | null;
  abort?: () => void;
};
