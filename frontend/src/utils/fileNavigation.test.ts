import { describe, expect, it } from "vitest";
import { isEmbeddedEditorView } from "./fileNavigation.ts";

describe("isEmbeddedEditorView", () => {
  it("matches the embedded office editors", () => {
    expect(isEmbeddedEditorView("wopiEditor")).toBe(true);
    expect(isEmbeddedEditorView("onlyOfficeEditor")).toBe(true);
  });

  it("does not match FileBrowser's own viewers and editor", () => {
    for (const view of ["preview", "markdownViewer", "docViewer", "editor", "listingView"]) {
      expect(isEmbeddedEditorView(view)).toBe(false);
    }
  });
});
