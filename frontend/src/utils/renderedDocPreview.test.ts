import { describe, expect, it } from "vitest";
import { isViewerRenderedDoc } from "./renderedDocPreview.ts";

// What the backend sends in docPreviewExtensions (folio formats, plus hwp/hwpx with office).
const serverDocs = ["docx", "epub", "md", "pdf", "pptx", "svg", "txt", "xlsx"];

describe("isViewerRenderedDoc", () => {
  it("keeps PDFs in the browser PDF viewer even though the server can render them", () => {
    expect(isViewerRenderedDoc("report.pdf", serverDocs, [])).toBe(false);
    expect(isViewerRenderedDoc("REPORT.PDF", serverDocs, [])).toBe(false);
  });

  it("does not render formats the backend does not serve as an original preview", () => {
    expect(isViewerRenderedDoc("book.epub", serverDocs, [])).toBe(false);
    expect(isViewerRenderedDoc("notes.txt", serverDocs, [])).toBe(false);
  });

  it("renders office documents the server can convert", () => {
    expect(isViewerRenderedDoc("letter.docx", serverDocs, [])).toBe(true);
    expect(isViewerRenderedDoc("Sheet.XLSX", serverDocs, [])).toBe(true);
  });

  it("needs the server to be able to render the format", () => {
    expect(isViewerRenderedDoc("form.hwp", serverDocs, [])).toBe(false);
    expect(isViewerRenderedDoc("form.hwp", [...serverDocs, "hwp"], [])).toBe(true);
  });

  it("respects extensions the user disabled viewing for", () => {
    expect(isViewerRenderedDoc("letter.docx", serverDocs, [".docx"])).toBe(false);
  });
});
