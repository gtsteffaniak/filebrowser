// Documents the viewer opens as an image rendered by the server through the "original" preview.
// PDFs are not in it: the browser shows them itself. Keep in sync with viewerConvertedDocExtensions
// in backend/internal/web/preview.go.
const VIEWER_RENDERED_DOC_EXTENSIONS = new Set([
  ".xps", ".mobi", ".fb2", ".cbz", ".svg",
  ".docx", ".pptx", ".xlsx", ".hwp", ".hwpx",
]);

/**
 * Whether the viewer shows a document as an image rendered by the server instead of opening the
 * file itself. docPreviewExtensions lists what the server can render (without the leading dot).
 */
export function isViewerRenderedDoc(
  fileName: string,
  docPreviewExtensions: readonly string[],
  disableViewingExt: readonly string[],
): boolean {
  const ext = `.${fileName.split(".").pop()?.toLowerCase() ?? ""}`;
  if (disableViewingExt.includes(ext) || !VIEWER_RENDERED_DOC_EXTENSIONS.has(ext)) {
    return false;
  }
  return docPreviewExtensions.includes(ext.slice(1));
}
