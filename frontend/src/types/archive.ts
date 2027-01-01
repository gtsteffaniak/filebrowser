export interface CreateArchiveOptions {
  fromSource: string;
  /** Defaults to fromSource */
  toSource?: string;
  paths: string[];
  destination: string;
  /** Defaults to the destination extension */
  format?: "zip" | "tar.gz";
  /** 0-9 for tar.gz, 0 = default */
  compression?: number;
  deleteAfter?: boolean;
}

export interface UnarchiveOptions {
  fromSource: string;
  /** Defaults to fromSource */
  toSource?: string;
  path: string;
  destination: string;
  filenameEncoding?: string;
  /** Inspect ZIP filenames without extracting */
  preview?: boolean;
  deleteAfter?: boolean;
}

export interface ArchiveResult {
  path: string;
}

export interface UnarchiveResult {
  path: string;
  source: string;
}

/** from backend archiveencoding.Preview */
export interface EncodingPreview {
  suggested: string;
  candidates: { encoding: string; names: string[] }[];
}
