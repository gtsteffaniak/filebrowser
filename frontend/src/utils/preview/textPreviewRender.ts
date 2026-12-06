import DOMPurify from "dompurify";
import { Marked } from "marked";

/** Renderer kinds returned by GET /api/resources/preview/text. */
export type TextPreviewKind = "plain" | "csv" | "markdown" | "html" | "css" | "code" | "rtf";

/** JSON payload returned by GET /api/resources/preview/text. Content is NOT sanitized by the server. */
export interface TextPreviewPayload {
  content: string;
  kind: TextPreviewKind;
  format: "text" | "html";
  truncated: boolean;
  size: number;
}

// Thumbnails (tiles) for HTML and markdown files never render images, whether the reference is
// relative, absolute, or data:. The full viewer is not affected: it keeps images and videos.

/** Elements that display an image. Their content is dropped with them. */
const IMAGE_FORBID_TAGS = ["img", "image", "picture"];

/** Attributes that make the browser fetch an image. */
const IMAGE_FORBID_ATTR = ["srcset", "background"];

// SVG elements that fetch an external file when their href points outside the document.
const EXTERNAL_HREF_ELEMENTS = new Set(["use", "feimage", "image"]);

type AttributeHookData = { attrName: string; attrValue: string; keepAttr: boolean };

function imagePolicyHook(node: Element, data: AttributeHookData): void {
  const tag = node.nodeName.toLowerCase();
  const name = data.attrName;
  const value = data.attrValue.trim();

  if ((name === "href" || name === "xlink:href") && EXTERNAL_HREF_ELEMENTS.has(tag)) {
    // In-document references like "#icon" are inline SVG and stay. Anything else is a fetch.
    if (!value.startsWith("#")) data.keepAttr = false;
    return;
  }
  // CSS url() can pull in a background image.
  if (name === "style" && /url\s*\(/i.test(value)) {
    data.keepAttr = false;
    return;
  }
  // <input type="image" src="..."> is an image button.
  if (name === "src" && tag === "input") {
    data.keepAttr = false;
  }
}

/**
 * Runs a DOMPurify sanitize call with the image policy hook active. Only the calls made inside
 * `sanitize` see the hook, so other callers of the shared DOMPurify instance are unchanged.
 */
export function withImagePolicy<T>(sanitize: () => T): T {
  DOMPurify.addHook("uponSanitizeAttribute", imagePolicyHook);
  try {
    return sanitize();
  } finally {
    DOMPurify.removeHook("uponSanitizeAttribute", imagePolicyHook);
  }
}

// Thumbnail tiles must not run scripts, apply the document's own styles, or load remote
// resources. Forbidding <style> and style attributes keeps the file from restyling the tile.
const TILE_SANITIZE_CONFIG = {
  USE_PROFILES: { html: true, mathMl: true },
  FORBID_TAGS: [
    "style", "link", "meta", "base", "iframe", "object", "embed",
    "form", "button", "textarea", "select", "script",
    ...IMAGE_FORBID_TAGS,
    // Thumbnails omit video. The full viewer keeps it.
    "video",
  ],
  FORBID_ATTR: ["style", ...IMAGE_FORBID_ATTR],
};

// Attributes that make the browser fetch or navigate. Removed only while sanitizing tiles,
// so the shared DOMPurify instance behaves the same for MarkdownViewer.vue.
// "background" is a legacy attribute on table, td, and th that browsers fetch as an image.
const URL_ATTRIBUTES = ["src", "srcset", "href", "xlink:href", "poster", "data", "action", "formaction", "background"];

let tileMode = false;
DOMPurify.addHook("afterSanitizeAttributes", (node: Element) => {
  if (!tileMode || typeof node.removeAttribute !== "function") {
    return;
  }
  for (const attr of URL_ATTRIBUTES) {
    node.removeAttribute(attr);
  }
  // Task-list checkboxes from markdown are kept, but always as disabled checkboxes.
  if (node.tagName === "INPUT") {
    node.setAttribute("type", "checkbox");
    node.setAttribute("disabled", "");
  }
});

/** Sanitizes untrusted HTML for a thumbnail tile. Returns an HTML string safe for v-html. */
export function sanitizeTileHtml(html: string): string {
  tileMode = true;
  try {
    return withImagePolicy(() => DOMPurify.sanitize(html, TILE_SANITIZE_CONFIG) as string);
  } finally {
    tileMode = false;
  }
}

/**
 * Visible text of an HTML fragment. Pass sanitized HTML only; the result is plain text
 * meant for textContent, never for v-html.
 */
export function plainTextFromHtml(html: string): string {
  return new DOMParser().parseFromString(html, "text/html").body.textContent ?? "";
}

const markdown = new Marked({ gfm: true });

/** Renders markdown the same way the viewer does (GFM), then sanitizes for a thumbnail tile. */
export function renderMarkdownTile(source: string): string {
  const html = markdown.parse(source, { async: false }) as string;
  return sanitizeTileHtml(html);
}
