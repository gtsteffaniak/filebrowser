const UNITS = ["bytes", "KB", "MB", "GB", "TB", "PB"] as const;
/** Longest extension, dot included, that may span several dots (e.g. .tar.gz) */
const MAX_COMPOUND_EXTENSION = 7;

export interface DirectoryCandidate {
  isDir?: boolean;
  type?: string;
}

export function getFileExtension(filename: string | null | undefined): string {
  if (typeof filename !== "string") {
    return "";
  }
  const firstDotIndex = filename.indexOf('.')
  // If no dot exists, return an empty string
  if (firstDotIndex === -1) {
    return ""
  }

  // Default: Get everything after the first dot
  const firstDotExtension = filename.slice(firstDotIndex)

  if (firstDotExtension === '.') {
    return ""
  }
  if (firstDotExtension.length <= MAX_COMPOUND_EXTENSION) {
    return firstDotExtension
  }

  // Otherwise, return everything after the last dot
  const lastDotIndex = filename.lastIndexOf('.')
  return filename.slice(lastDotIndex)
}

export function removeLeadingDot(filename: string | undefined): string {
  if (filename === undefined) {
    return ""
  }
  return filename.startsWith(".") ? filename.slice(1) : filename;
}

export function formatDuration(seconds: number | undefined): string {
  if (seconds === undefined || !Number.isFinite(seconds) || seconds < 0) {
    return '';
  }
  const totalSeconds = Math.floor(seconds);
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const secs = totalSeconds % 60;
  if (hours > 0) {
    return `${hours}:${String(minutes).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
  }
  return `${minutes}:${String(secs).padStart(2, '0')}`;
}

export function getTypeFromMime(mimeType: string | null | undefined): string {
  if (typeof mimeType !== 'string') return '';
  const parts = mimeType.split('/');
  return parts.length === 2 ? (parts[1]?.toLowerCase() ?? '') : '';
}

export function removeExtension(filename: string | null | undefined): string {
  if (typeof filename !== 'string') return '';
  const lastDot = filename.lastIndexOf('.');
  // A leading dot marks a hidden file, not an extension.
  if (lastDot <= 0) return filename;
  return filename.slice(0, lastDot);
}

/**
 * Shared directory check for listing/selection items. Keeps download prompt selection,
 * chunked dispatch, and archive naming in agreement.
 */
export function isDirectoryItem(item: DirectoryCandidate | null | undefined): boolean {
  return item?.isDir === true || item?.type === "directory";
}

export function getHumanReadableFilesize(fileSizeBytes = 0): string {
  let size = fileSizeBytes;
  let unit = 0;
  while (size >= 1024 && unit < UNITS.length - 1) {
    size /= 1024;
    unit += 1;
  }
  return `${size.toFixed(1)} ${UNITS.at(unit)}`;
}
