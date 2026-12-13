// Views that embed a third-party office editor (OnlyOffice, or Collabora
// through WOPI) in an iframe. They count as single-file views (previewViews in
// constants.ts), but must not get previous/next file navigation: the editor
// keeps its unsaved changes to itself, so FileBrowser's save-before-leaving
// check can't protect them, and the buttons are drawn over the editor's UI.
// Both editors have their own close button.
export const embeddedEditorViews: readonly string[] = ["onlyOfficeEditor", "wopiEditor"];

export function isEmbeddedEditorView(view: string): boolean {
  return embeddedEditorViews.includes(view);
}
