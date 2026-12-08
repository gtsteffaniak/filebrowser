export function getFileExtension(filename) {
  if (typeof filename !== 'string') {
    return ''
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
  // If it's 7 or fewer characters (including the dot), return it
  if (firstDotExtension.length <= 7) {
    return firstDotExtension
  }

  // Otherwise, return everything after the last dot
  const lastDotIndex = filename.lastIndexOf('.')
  return filename.slice(lastDotIndex)
}

export function removeLeadingDot(filename) {
  if (filename === undefined) {
    return ""
  }
  return filename.startsWith(".") ? filename.slice(1) : filename;
}

export function formatDuration(seconds) {
  if (!Number.isFinite(seconds) || seconds < 0) {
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

export function getTypeFromMime(mimeType) {
  if (typeof mimeType !== 'string') return '';
  const parts = mimeType.split('/');
  return parts.length === 2 ? parts[1].toLowerCase() : '';
}

export function removeExtension(filename) {
  if (typeof filename !== 'string') return '';
  const lastDot = filename.lastIndexOf('.');
  if (lastDot === -1) return filename;
  if (lastDot === 0) return filename;
  return filename.slice(0, lastDot);
}

/**
 * Shared directory check for listing/selection items. Keeps download prompt selection,
 * chunked dispatch, and archive naming in agreement.
 */
export function isDirectoryItem(item) {
  return item?.isDir === true || item?.type === "directory";
}

export function getHumanReadableFilesize(fileSizeBytes) {
    let size;   // size in the specified unit
    let unit;  // the unit name
    unit = 'bytes';
    size = fileSizeBytes;

    switch (true) {
        case fileSizeBytes < 1024:
            break;
        case fileSizeBytes < 1024 ** 2:  // 1 KB - 1 MB
            size = fileSizeBytes / 1024;
            unit = 'KB';
            break;
        case fileSizeBytes < 1024 ** 3:  // 1 MB - 1 GB
            size = fileSizeBytes / (1024 ** 2);
            unit = 'MB';
            break;
        case fileSizeBytes < 1024 ** 4:  // 1 GB - 1 TB
            size = fileSizeBytes / (1024 ** 3);
            unit = 'GB';
            break;
        case fileSizeBytes < 1024 ** 5:  // 1 TB - 1 PB
            size = fileSizeBytes / (1024 ** 4);
            unit = 'TB';
            break;
        default:  // >= 1 PB
            size = fileSizeBytes / (1024 ** 5);
            unit = 'PB';
            break;
    }
    return `${size.toFixed(1)} ${unit}`;
}
