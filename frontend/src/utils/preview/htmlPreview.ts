import DOMPurify from "dompurify";
import { getters, state } from "@/store/index.ts";
import { getCachedViewToken } from "@/api/viewToken.js";
import { getViewURL } from "@/api/resources.js";
import { buildItemUrl, getParentDir, resolveRelativePath } from "@/utils/files/url.ts";

const HTML_SANITIZE_CONFIG = {
  USE_PROFILES: { html: true, svg: true, svgFilters: true },
  WHOLE_DOCUMENT: true,
  ADD_TAGS: ["link"],
  FORBID_TAGS: ["iframe", "object", "embed", "form", "base", "meta", "script"],
  FORBID_ATTR: ["target", "formaction"],
};

/**
 * Sandboxed HTML preview iframe flags (no allow-scripts — scripts must never share an origin with the parent).
 * allow-popups-to-escape-sandbox lets external links (target=_blank, rel=noopener) open as normal
 * pages instead of inheriting the script-less sandbox and breaking.
 */
export const HTML_PREVIEW_SANDBOX =
  "allow-same-origin allow-popups allow-popups-to-escape-sandbox allow-top-navigation-by-user-activation";

// Firefox does not match CSP 'self' against the parent origin inside synthetic
// documents (blob:/about:srcdoc), so the concrete origin is listed as well.
// Chromium and WebKit accept 'self'; keeping both is harmless and portable.
const PREVIEW_ORIGIN =
  typeof window !== "undefined" ? window.location.origin : "";
const SAME_ORIGIN = PREVIEW_ORIGIN ? `'self' ${PREVIEW_ORIGIN}` : "'self'";

// Passive resources may load from any HTTPS origin, matching normal HTML.
// Scripts stay disabled (the iframe sandbox has no allow-scripts, and a script
// in a same-origin frame could reach the parent app), and connect-src/frame-src
// stay locked down.
export const HTML_PREVIEW_CSP =
  `default-src 'none'; script-src 'none'; img-src ${SAME_ORIGIN} https: data: blob:; media-src ${SAME_ORIGIN} https: data: blob:; style-src ${SAME_ORIGIN} https: 'unsafe-inline' data:; font-src ${SAME_ORIGIN} https: data: blob:; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-src 'none'`;

// A quoted URL is delimited by its quotes, so its inner spaces are captured and
// trimmed later. An unquoted URL must start and end with a non-space character
// so it cannot trade whitespace with the surrounding \s*, which made an
// unterminated `url(` followed by many spaces backtrack in polynomial time.
const CSS_URL_PATTERN = /url\(\s*(?:(['"])([^'")]+)\1|([^'")\s](?:[^'")]*[^'")\s])?))\s*\)/gi;
const CSS_IMPORT_URL_PATTERN = /@import\s+url\(\s*['"]?([^'")\s]+)['"]?\s*\)/gi;
const CSS_IMPORT_STRING_PATTERN = /@import\s+['"]([^'"]+)['"]/gi;

const REWRITABLE_LINK_RELS = new Set([
  "stylesheet",
  "style",
  "icon",
  "shortcut icon",
  "apple-touch-icon",
  "preload",
  "prefetch",
  "modulepreload",
  "manifest",
  "font",
]);

const RESOURCE_ATTRIBUTES: Array<[string, string]> = [
  ["link", "href"],
  ["img", "src"],
  ["video", "src"],
  ["video", "poster"],
  ["audio", "src"],
  ["source", "src"],
  ["track", "src"],
  ["image", "href"],
  ["image", "xlink:href"],
  ["use", "href"],
  ["use", "xlink:href"],
  ["a", "href"],
];

const ALLOWED_ABSOLUTE_URI_PATTERN = /^(https?:|data:|mailto:|tel:|#)/i;

function viewTokenForSibling(
  resolvedPath: string,
  baseFilePath: string,
): string | undefined {
  const items = state.req?.parentDirItems;
  if (!items?.length) {
    return undefined;
  }

  const exact = items.find((entry) => entry.path === resolvedPath);
  if (exact?.viewToken) {
    return exact.viewToken;
  }

  const resolvedDir = getParentDir(resolvedPath);
  const baseDir = getParentDir(baseFilePath);
  if (resolvedDir !== baseDir) {
    return undefined;
  }

  const name = resolvedPath.split("/").filter(Boolean).pop();
  if (!name) {
    return undefined;
  }

  const item = items.find((entry) => {
    if (entry.name !== name) {
      return false;
    }
    if (entry.path) {
      return getParentDir(entry.path) === resolvedDir;
    }
    return resolvedDir === baseDir;
  });
  return item?.viewToken;
}

export function isLocalResourceReference(href: string): boolean {
  if (!href) {
    return false;
  }
  const trimmed = href.trim();
  if (trimmed.startsWith("#")) {
    return false;
  }
  return !/^[a-z][a-z0-9+.-]*:/i.test(trimmed) && !trimmed.startsWith("//");
}

export function buildPreviewResourceUrl(
  href: string,
  baseFilePath: string,
  source: string,
): string {
  if (!href || !isLocalResourceReference(href)) {
    return href;
  }

  const resolvedPath = resolveRelativePath(baseFilePath, href);
  const viewToken =
    viewTokenForSibling(resolvedPath, baseFilePath) ??
    state.req?.viewToken ??
    getCachedViewToken(source);

  try {
    const viewUrl = getters.isShare()
      ? getViewURL(
          source,
          resolvedPath,
          viewToken,
          {
            path: state.shareInfo.subPath,
            hash: state.shareInfo.hash,
          },
          false,
          resolvedPath,
        )
      : getViewURL(source, resolvedPath, viewToken, null, false, resolvedPath);
    return viewUrl ?? href;
  } catch {
    return href;
  }
}

function shouldRewriteLinkHref(element: Element): boolean {
  const rel = (element.getAttribute("rel") ?? "stylesheet").toLowerCase();
  return rel.split(/\s+/).some((token) => REWRITABLE_LINK_RELS.has(token));
}

function rewriteAttribute(
  element: Element,
  attribute: string,
  baseFilePath: string,
  source: string,
): void {
  const value = element.getAttribute(attribute);
  if (!value) {
    return;
  }
  element.setAttribute(attribute, buildPreviewResourceUrl(value, baseFilePath, source));
}

export function rewriteSrcset(
  srcset: string,
  baseFilePath: string,
  source: string,
): string {
  return srcset
    .split(",")
    .map((part) => {
      const trimmed = part.trim();
      if (!trimmed) {
        return "";
      }
      const spaceIndex = trimmed.search(/\s/);
      const url = spaceIndex === -1 ? trimmed : trimmed.slice(0, spaceIndex);
      const descriptor = spaceIndex === -1 ? "" : trimmed.slice(spaceIndex + 1).trim();
      const rewrittenUrl = buildPreviewResourceUrl(url, baseFilePath, source);
      return descriptor ? `${rewrittenUrl} ${descriptor}` : rewrittenUrl;
    })
    .filter(Boolean)
    .join(", ");
}

export function rewriteCssContent(
  css: string,
  baseFilePath: string,
  source: string,
): string {
  let result = css.replace(CSS_URL_PATTERN, (_match, quote: string | undefined, quotedUrl: string | undefined, bareUrl: string | undefined) => {
    const url = quotedUrl ?? bareUrl ?? "";
    const mark = quote ?? "";
    const rewritten = buildPreviewResourceUrl(url.trim(), baseFilePath, source);
    return `url(${mark}${rewritten}${mark})`;
  });
  result = result.replace(CSS_IMPORT_URL_PATTERN, (_match, url: string) => {
    const rewritten = buildPreviewResourceUrl(url.trim(), baseFilePath, source);
    return `@import url(${rewritten})`;
  });
  result = result.replace(CSS_IMPORT_STRING_PATTERN, (_match, url: string) => {
    const rewritten = buildPreviewResourceUrl(url.trim(), baseFilePath, source);
    return `@import "${rewritten}"`;
  });
  return result;
}

function blockUnsafeUriAttributes(
  _node: Element,
  data: { attrName: string; attrValue: string; keepAttr: boolean },
): void {
  if (data.attrName !== "href" && data.attrName !== "src" && data.attrName !== "xlink:href") {
    return;
  }
  const value = data.attrValue.trim();
  if (!/^[a-z][a-z0-9+.-]*:/i.test(value)) {
    return;
  }
  if (!ALLOWED_ABSOLUTE_URI_PATTERN.test(value)) {
    data.keepAttr = false;
  }
}

export function rewriteHtmlResources(
  doc: Document,
  baseFilePath: string,
  source: string,
): void {
  for (const [tag, attribute] of RESOURCE_ATTRIBUTES) {
    for (const element of doc.querySelectorAll(tag)) {
      if (!element.hasAttribute(attribute)) {
        continue;
      }
      if (tag === "link" && !shouldRewriteLinkHref(element)) {
        continue;
      }
      if (tag === "a") {
        const href = element.getAttribute("href");
        if (!href || !isLocalResourceReference(href)) {
          continue;
        }
      }
      rewriteAttribute(element, attribute, baseFilePath, source);
    }
  }

  for (const element of doc.querySelectorAll("img[srcset], source[srcset]")) {
    const srcset = element.getAttribute("srcset");
    if (srcset) {
      element.setAttribute("srcset", rewriteSrcset(srcset, baseFilePath, source));
    }
  }
}

export function rewriteDocumentStyles(
  doc: Document,
  baseFilePath: string,
  source: string,
): void {
  for (const styleEl of doc.querySelectorAll("style")) {
    const css = styleEl.textContent;
    if (css) {
      styleEl.textContent = rewriteCssContent(css, baseFilePath, source);
    }
  }

  for (const element of doc.querySelectorAll("[style]")) {
    const style = element.getAttribute("style");
    if (style) {
      element.setAttribute("style", rewriteCssContent(style, baseFilePath, source));
    }
  }
}

function buildHtmlViewerUrl(source: string, filePath: string): string {
  const pathOnly = filePath.split(/[?#]/)[0];
  const hashIndex = filePath.indexOf("#");
  const url = new URL(buildItemUrl(source, pathOnly, true), window.location.origin);
  // Keep the in-page anchor (page.html#section) so cross-page links land on the target section.
  if (hashIndex >= 0) url.hash = filePath.slice(hashIndex + 1);
  return url.href;
}

/** Same-origin FileBrowser viewer routes only (used to gate target="_top"). */
export function isAllowedTopNavigationUrl(href: string, source: string): boolean {
  try {
    const url = new URL(href, window.location.origin);
    if (url.origin !== window.location.origin || url.username || url.password) {
      return false;
    }
    const prefix = new URL(buildItemUrl(source, "/", true), window.location.origin);
    const prefixPath = prefix.pathname.endsWith("/")
      ? prefix.pathname
      : `${prefix.pathname}/`;
    if (!url.pathname.startsWith(prefixPath)) {
      return false;
    }
    const relative = decodeURIComponent(url.pathname.slice(prefixPath.length));
    // biome-ignore lint/suspicious/noControlCharactersInRegex: Reject control characters in navigation paths.
    if (!relative || !/\.html?$/i.test(relative) || /[\x00-\x1f\\]/.test(relative)) {
      return false;
    }
    return !relative.split("/").some((part) => part === "." || part === "..");
  } catch {
    return false;
  }
}

function applyPreviewLinkTargets(doc: ParentNode, source: string, pageViewerUrls: Set<string>): void {
  for (const anchor of doc.querySelectorAll("a[href]")) {
    const href = anchor.getAttribute("href") ?? "";
    if (pageViewerUrls.has(href) && isAllowedTopNavigationUrl(href, source)) {
      anchor.setAttribute("target", "_top");
      continue;
    }
    if (/^https?:/i.test(href)) {
      anchor.setAttribute("target", "_blank");
      anchor.setAttribute("rel", "noopener noreferrer");
    }
  }
}

// Default page colours: black text on a white canvas. Placed first in <head>, so any
// colours the page declares later in its own styles override these defaults.
const PREVIEW_DEFAULT_STYLE = "html{color-scheme:light;background-color:#fff;color:#000}";

function wrapPreviewDocument(htmlEl: HTMLElement): string {
  const doc = htmlEl.ownerDocument;
  const head = doc.head ?? htmlEl.querySelector("head");
  if (head) {
    const charset = doc.createElement("meta");
    charset.setAttribute("charset", "utf-8");
    head.insertBefore(charset, head.firstChild);

    const csp = doc.createElement("meta");
    csp.setAttribute("http-equiv", "Content-Security-Policy");
    csp.setAttribute("content", HTML_PREVIEW_CSP);
    head.insertBefore(csp, charset.nextSibling);

    const defaults = doc.createElement("style");
    defaults.textContent = PREVIEW_DEFAULT_STYLE;
    head.insertBefore(defaults, csp.nextSibling);
  }
  return `<!DOCTYPE html>\n${htmlEl.outerHTML}`;
}

export interface PreviewFrame {
  location: Pick<Location, "replace">;
}

export interface HtmlPreview {
  srcdoc: string;
}

export function buildHtmlPreview(
  content: string,
  filePath: string,
  source: string,
): HtmlPreview {
  const doc = new DOMParser().parseFromString(content, "text/html");
  const pageLinks = new Map<string, string>();
  for (const anchor of doc.querySelectorAll("a[href]")) {
    const href = anchor.getAttribute("href") ?? "";
    if (!isLocalResourceReference(href)) continue;
    const resolved = resolveRelativePath(filePath, href);
    const pathOnly = resolved.split(/[?#]/)[0];
    if (!pathOnly || !/\.html?$/i.test(pathOnly)) continue;
    pageLinks.set(
      buildPreviewResourceUrl(href, filePath, source),
      buildHtmlViewerUrl(source, resolved),
    );
  }
  rewriteHtmlResources(doc, filePath, source);
  rewriteDocumentStyles(doc, filePath, source);

  const serialized = `<!DOCTYPE html>\n${doc.documentElement.outerHTML}`;

  DOMPurify.addHook("uponSanitizeAttribute", blockUnsafeUriAttributes);
  try {
    const sanitized = DOMPurify.sanitize(serialized, {
      ...HTML_SANITIZE_CONFIG,
      RETURN_DOM: true,
    }) as HTMLElement;

    for (const anchor of sanitized.querySelectorAll("a")) {
      anchor.removeAttribute("data-filebrowser-html-link");
    }

    const pageViewerUrls = new Set<string>();
    for (const anchor of sanitized.querySelectorAll("a[href]")) {
      const viewerURL = pageLinks.get(anchor.getAttribute("href") ?? "");
      if (!viewerURL || !isAllowedTopNavigationUrl(viewerURL, source)) {
        continue;
      }
      anchor.setAttribute("href", viewerURL);
      pageViewerUrls.add(viewerURL);
    }

    applyPreviewLinkTargets(sanitized, source, pageViewerUrls);

    return { srcdoc: wrapPreviewDocument(sanitized) };
  } finally {
    DOMPurify.removeHook("uponSanitizeAttribute", blockUnsafeUriAttributes);
  }
}

// Keep iframe document updates out of the browser's joint session history.
// With allow-same-origin (and no allow-scripts), blob documents are same-origin
// so subresources use the session cookie; only sanitized HTML is loaded here.
export function createHtmlPreviewLoader(
  createURL: (html: string) => string = (html) =>
    URL.createObjectURL(new Blob([html], { type: "text/html;charset=utf-8" })),
  revokeURL: (url: string) => void = (url) => URL.revokeObjectURL(url),
) {
  let currentURL: string | null = null;
  let currentFrame: PreviewFrame | null = null;
  let currentHTML: string | null = null;

  return {
    load(frame: PreviewFrame, html: string) {
      if (frame === currentFrame && html === currentHTML) return;
      const nextURL = createURL(html);
      try {
        // replace(), rather than assigning src/srcdoc, avoids creating an
        // iframe history entry alongside each app-router navigation.
        frame.location.replace(nextURL);
      } catch (error) {
        revokeURL(nextURL);
        throw error;
      }
      const previousURL = currentURL;
      currentURL = nextURL;
      currentFrame = frame;
      currentHTML = html;
      if (previousURL !== null) revokeURL(previousURL);
    },
    dispose() {
      if (currentURL !== null) revokeURL(currentURL);
      currentURL = null;
      currentFrame = null;
      currentHTML = null;
    },
  };
}
