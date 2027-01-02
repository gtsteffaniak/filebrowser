import { describe, expect, it, vi } from "vitest";

vi.mock("@/utils/config/constants", () => ({
  globalVars: {
    baseURL: "/",
    externalUrl: "",
  },
}));

vi.mock("@/store", () => ({
  getters: { isShare: () => false },
  state: {
    shareInfo: { subPath: "", hash: "", token: "" },
    req: {
      parentDirItems: [
        { name: "app.js", path: "/files/app.js", viewToken: "view-token" },
        { name: "theme.css", path: "/files/theme.css", viewToken: "view-token" },
        { name: "app.js", path: "/pages/app.js", viewToken: "view-token" },
        { name: "theme.css", path: "/pages/theme.css", viewToken: "view-token" },
        { name: "a.png", path: "/pages/a.png", viewToken: "view-token" },
        { name: "small.png", path: "/docs/small.png", viewToken: "view-token" },
        { name: "large.png", path: "/docs/large.png", viewToken: "view-token" },
        { name: "roboto.woff2", path: "/site/fonts/roboto.woff2", viewToken: "view-token" },
        { name: "bg.png", path: "/images/bg.png", viewToken: "view-token" },
        { name: "photo.jpg", path: "/pages/photo.jpg", viewToken: "view-token" },
        { name: "photo-2x.jpg", path: "/pages/photo-2x.jpg", viewToken: "view-token" },
        { name: "other.html", path: "/pages/other.html", viewToken: "view-token" },
      ],
    },
  },
}));

vi.mock("@/api/resources", () => ({
  getDownloadURL: (_source: string, path: string) =>
    `http://localhost/api/resources/download?file=${encodeURIComponent(path)}&inline=true`,
  getViewURL: (
    _source: string,
    path: string,
    viewToken: string | undefined,
    allowDownloadFallback: boolean,
  ) => {
    if (viewToken) {
      return `http://localhost/api/resources/view?file=${encodeURIComponent(path)}&viewToken=${viewToken}`;
    }
    if (allowDownloadFallback) {
      return `http://localhost/api/resources/download?file=${encodeURIComponent(path)}&inline=true`;
    }
    return null;
  },
}));

vi.mock("@/api/media", () => ({}));

import {
  HTML_PREVIEW_CSP,
  HTML_PREVIEW_SANDBOX,
  buildHtmlPreview,
  buildPreviewResourceUrl,
  createHtmlPreviewLoader,
  isAllowedTopNavigationUrl,
  isLocalResourceReference,
  rewriteCssContent,
  rewriteSrcset,
} from "../htmlPreview.ts";
import { state } from "@/store/index.ts";

function loadedReq() {
  if (!state.req) throw new Error("expected a loaded request");
  return state.req;
}

describe("HTML_PREVIEW_SANDBOX constant", () => {
  it("uses same-origin without scripts so the session cookie reaches subresources", () => {
    expect(HTML_PREVIEW_SANDBOX).toContain("allow-same-origin");
    expect(HTML_PREVIEW_SANDBOX).not.toContain("allow-scripts");
  });

  it("lets external popups escape the sandbox so they render normally", () => {
    expect(HTML_PREVIEW_SANDBOX.split(/\s+/)).toContain("allow-popups-to-escape-sandbox");
  });

  it("never combines allow-scripts with allow-same-origin (XSS breakout risk)", () => {
    const tokens = HTML_PREVIEW_SANDBOX.split(/\s+/);
    expect(tokens.includes("allow-scripts") && tokens.includes("allow-same-origin")).toBe(false);
  });

  it("allows https passive resources but never scripts", () => {
    expect(HTML_PREVIEW_CSP).toContain("img-src");
    expect(HTML_PREVIEW_CSP).toContain("https:");
    expect(HTML_PREVIEW_CSP).toContain("script-src 'none'");
    expect(HTML_PREVIEW_CSP).not.toContain("script-src https:");
    expect(HTML_PREVIEW_CSP).toContain("connect-src 'none'");
  });
});

describe(isLocalResourceReference, () => {
  it("treats relative paths as local", () => {
    expect(isLocalResourceReference("./style.css")).toBe(true);
    expect(isLocalResourceReference("../img/a.png")).toBe(true);
    expect(isLocalResourceReference("script.js")).toBe(true);
  });

  it("rejects absolute and dangerous protocols", () => {
    expect(isLocalResourceReference("https://example.com/a.css")).toBe(false);
    expect(isLocalResourceReference("//cdn.example.com/a.css")).toBe(false);
    expect(isLocalResourceReference("file:///etc/passwd")).toBe(false);
    expect(isLocalResourceReference("javascript:alert(1)")).toBe(false);
    expect(isLocalResourceReference("data:text/html,<script>")).toBe(false);
    expect(isLocalResourceReference("vbscript:alert(1)")).toBe(false);
  });

  it("rejects fragment-only references", () => {
    expect(isLocalResourceReference("#section")).toBe(false);
  });
});

describe(buildPreviewResourceUrl, () => {
  it("rewrites relative paths for same-directory siblings", () => {
    const base = "/files/index.html";
    expect(buildPreviewResourceUrl("./app.js", base, "src")).toContain(
      encodeURIComponent("/files/app.js"),
    );
    expect(buildPreviewResourceUrl("theme.css", base, "src")).toContain(
      encodeURIComponent("/files/theme.css"),
    );
  });

  it("leaves paths outside the sibling directory unchanged when no token exists", () => {
    expect(buildPreviewResourceUrl("../img/a.png", "/files/index.html", "src")).toBe(
      "../img/a.png",
    );
  });

  it("does not match sibling tokens from a different directory", () => {
    const original = loadedReq().parentDirItems;
    loadedReq().parentDirItems = [
      { name: "app.js", path: "/other/app.js", viewToken: "wrong-token" },
    ];
    try {
      const url = buildPreviewResourceUrl("app.js", "/files/index.html", "src");
      expect(url).toBe("app.js");
      expect(url).not.toContain("wrong-token");
    } finally {
      loadedReq().parentDirItems = original;
    }
  });

  it("leaves external URLs unchanged", () => {
    const url = "https://cdn.example.com/lib.js";
    expect(buildPreviewResourceUrl(url, "/files/index.html", "src")).toBe(url);
  });
});

describe(rewriteSrcset, () => {
  it("rewrites each candidate URL", () => {
    const result = rewriteSrcset(
      "small.png 1x, large.png 2x",
      "/docs/index.html",
      "src",
    );
    expect(result).toContain(encodeURIComponent("/docs/small.png"));
    expect(result).toContain(encodeURIComponent("/docs/large.png"));
    expect(result).toContain("1x");
    expect(result).toContain("2x");
  });
});

describe(rewriteCssContent, () => {
  it("rewrites url() and @import references", () => {
    const css = `
      @import "fonts/roboto.woff2";
      body { background: url('../images/bg.png'); }
    `;
    const rewritten = rewriteCssContent(css, "/site/page.html", "src");
    expect(rewritten).toContain(encodeURIComponent("/site/fonts/roboto.woff2"));
    expect(rewritten).toContain(encodeURIComponent("/images/bg.png"));
  });

  it("handles an unterminated url( followed by long whitespace quickly", () => {
    const css = `body { background: url(${" ".repeat(50000)}a${" ".repeat(50000)}`;
    const start = performance.now();
    expect(rewriteCssContent(css, "/site/page.html", "src")).toBe(css);
    expect(performance.now() - start).toBeLessThan(1000);
  });

  it("rewrites quoted urls that have spaces inside the quotes", () => {
    const rewritten = rewriteCssContent(
      `a { background: url(" ../images/bg.png "); } b { src: url( 'fonts/roboto.woff2 ' ); }`,
      "/site/page.html",
      "src",
    );
    expect(rewritten).toContain(encodeURIComponent("/images/bg.png"));
    expect(rewritten).toContain(encodeURIComponent("/site/fonts/roboto.woff2"));
  });

  it("handles an unterminated quoted url( followed by long whitespace quickly", () => {
    const css = `body { background: url("${" ".repeat(50000)}a${" ".repeat(50000)}`;
    const start = performance.now();
    expect(rewriteCssContent(css, "/site/page.html", "src")).toBe(css);
    expect(performance.now() - start).toBeLessThan(1000);
  });
});

describe(isAllowedTopNavigationUrl, () => {
  it("accepts in-app HTML viewer routes for the active source", () => {
    const href = `${window.location.origin}/files/src/pages/other.html`;
    expect(isAllowedTopNavigationUrl(href, "src")).toBe(true);
  });

  it("rejects external and non-html viewer paths", () => {
    expect(isAllowedTopNavigationUrl("https://evil.test/x.html", "src")).toBe(false);
    expect(isAllowedTopNavigationUrl(`${window.location.origin}/files/src/pages/other.txt`, "src")).toBe(false);
  });
});

describe(buildHtmlPreview, () => {
  it("keeps the fragment on cross-page viewer links", () => {
    const { srcdoc } = buildHtmlPreview('<a href="other.html#section-2">Next</a>', "/pages/index.html", "src");
    const anchor = new DOMParser().parseFromString(srcdoc, "text/html").querySelector("a");
    expect(anchor?.getAttribute("target")).toBe("_top");
    expect(anchor?.getAttribute("href")).toBe(`${window.location.origin}/files/src/pages/other.html#section-2`);
  });

  it("routes same-source HTML links to the viewer with target=_top", () => {
    const { srcdoc } = buildHtmlPreview('<a href="other.html">Next</a>', "/pages/index.html", "src");
    const doc = new DOMParser().parseFromString(srcdoc, "text/html");
    const anchor = doc.querySelector("a");
    expect(anchor?.getAttribute("target")).toBe("_top");
    expect(anchor?.getAttribute("href")).toBe(`${window.location.origin}/files/src/pages/other.html`);
    expect(anchor?.getAttribute("href")).not.toContain("viewToken");
    expect(doc.querySelector("script")).toBeNull();
  });

  it("opens external http(s) links in a new tab", () => {
    const { srcdoc } = buildHtmlPreview('<a href="https://example.com/page">External</a>', "/index.html", "src");
    const anchor = new DOMParser().parseFromString(srcdoc, "text/html").querySelector("a");
    expect(anchor?.getAttribute("target")).toBe("_blank");
    expect(anchor?.getAttribute("rel")).toBe("noopener noreferrer");
  });

  it("rewrites linked assets and strips user scripts from the preview document", () => {
    const html = `<!DOCTYPE html>
<html>
<head>
  <link rel="stylesheet" href="theme.css">
  <script src="app.js"></script>
</head>
<body>
  <img src="photo.jpg" srcset="photo.jpg 1x, photo-2x.jpg 2x">
  <a href="other.html">Next</a>
</body>
</html>`;

    const { srcdoc } = buildHtmlPreview(html, "/pages/index.html", "src");
    expect(srcdoc).toContain(encodeURIComponent("/pages/theme.css"));
    expect(srcdoc).toContain(encodeURIComponent("/pages/photo.jpg"));
    const rendered = new DOMParser().parseFromString(srcdoc, "text/html");
    expect(rendered.querySelector("a")?.getAttribute("href")).toBe(
      `${window.location.origin}/files/src/pages/other.html`,
    );
    expect(srcdoc).not.toContain("app.js");
    expect(srcdoc).not.toContain("<script src=");
    expect(srcdoc).not.toContain("javascript:");
  });

  it("strips dangerous protocols from attributes", () => {
    const html = `<html><body><a href="javascript:alert(1)">bad</a></body></html>`;
    const { srcdoc } = buildHtmlPreview(html, "/index.html", "src");
    expect(srcdoc).not.toContain("javascript:");
  });

  it("declares UTF-8, CSP, and preserves multilingual text", () => {
    const text = "中文 — café € 🎥";
    const { srcdoc } = buildHtmlPreview(`<p>${text}</p><meta http-equiv="refresh" content="0;url=https://evil.test">`, "/index.html", "src");
    const doc = new DOMParser().parseFromString(srcdoc, "text/html");
    expect(doc.head.firstElementChild?.getAttribute("charset")).toBe("utf-8");
    expect(doc.querySelector('meta[http-equiv="Content-Security-Policy"]')?.getAttribute("content")).toBe(HTML_PREVIEW_CSP);
    expect(doc.querySelector("p")?.textContent).toBe(text);
    expect(doc.querySelector('meta[http-equiv="refresh"]')).toBeNull();
  });

  it("does not honor forged navigation markers from uploaded HTML", () => {
    const { srcdoc } = buildHtmlPreview('<a href="https://evil.test/page.html" data-filebrowser-html-link="true">External</a>', "/index.html", "src");
    const doc = new DOMParser().parseFromString(srcdoc, "text/html");
    expect(doc.querySelector("a")?.hasAttribute("data-filebrowser-html-link")).toBe(false);
    expect(doc.querySelector("a")?.getAttribute("target")).toBe("_blank");
  });

  it("preserves inline SVG", () => {
    const html = `<html><body><svg viewBox="0 0 10 10"><circle cx="5" cy="5" r="4"/></svg></body></html>`;
    const { srcdoc } = buildHtmlPreview(html, "/index.html", "src");
    expect(srcdoc).toContain("<svg");
    expect(srcdoc).toContain("<circle");
  });
});

describe("buildHtmlPreview default colours", () => {
  it("defaults the page to black text on a white background", () => {
    const { srcdoc } = buildHtmlPreview("<p>hi</p>", "/index.html", "src");
    expect(srcdoc).toContain("background-color:#fff");
    expect(srcdoc).toContain("color:#000");
  });

  it("places the default colours before the page's own styles", () => {
    const html = "<style>p{color:red}</style><p>hi</p>";
    const { srcdoc } = buildHtmlPreview(html, "/index.html", "src");
    expect(srcdoc.indexOf("color:#000")).toBeLessThan(srcdoc.indexOf("color:red"));
  });
});

function setup() {
  let serial = 0;
  const createURL = vi.fn(() => `blob:preview-${++serial}`);
  const revokeURL = vi.fn();
  const frame = { location: { replace: vi.fn() } };
  return { frame, createURL, revokeURL, loader: createHtmlPreviewLoader(createURL, revokeURL) };
}

describe("HTML preview history", () => {
  it("marks the default blob as UTF-8", () => {
    let blob: Blob | undefined;
    const createObjectURL = vi.fn((value: Blob) => { blob = value; return "blob:utf8"; });
    vi.stubGlobal("URL", { createObjectURL, revokeObjectURL: vi.fn() });
    try {
      const loader = createHtmlPreviewLoader();
      loader.load({ location: { replace: vi.fn() } }, "中文 — café € 🎥");
      expect(blob?.type).toBe("text/html;charset=utf-8");
      loader.dispose();
    } finally {
      vi.unstubAllGlobals();
    }
  });
  it("replaces the frame document for each page and avoids duplicate renders", () => {
    const { frame, createURL, revokeURL, loader } = setup();
    loader.load(frame, "index");
    loader.load(frame, "post");
    loader.load(frame, "post");
    expect(frame.location.replace.mock.calls).toEqual([["blob:preview-1"], ["blob:preview-2"]]);
    expect(createURL).toHaveBeenCalledTimes(2);
    expect(revokeURL).toHaveBeenCalledWith("blob:preview-1");
  });
  it("reloads the document when browser Back selects the earlier app route", () => {
    const { frame, loader } = setup();
    loader.load(frame, "index");
    loader.load(frame, "post");
    loader.load(frame, "index");
    expect(frame.location.replace).toHaveBeenCalledTimes(3);
  });
  it("renders into a recreated iframe and releases URLs on unmount", () => {
    const { frame, loader, revokeURL } = setup();
    loader.load(frame, "index");
    const replacement = { location: { replace: vi.fn() } };
    loader.load(replacement, "index");
    expect(replacement.location.replace).toHaveBeenCalledWith("blob:preview-2");
    loader.dispose();
    loader.dispose();
    expect(revokeURL.mock.calls).toEqual([["blob:preview-1"], ["blob:preview-2"]]);
  });
  it("releases a failed navigation URL without discarding the current document", () => {
    const { frame, loader, revokeURL } = setup();
    loader.load(frame, "index");
    frame.location.replace.mockImplementationOnce(() => { throw new Error("blocked"); });
    expect(() => loader.load(frame, "post")).toThrow("blocked");
    expect(revokeURL).toHaveBeenCalledWith("blob:preview-2");
    expect(revokeURL).not.toHaveBeenCalledWith("blob:preview-1");
    loader.dispose();
    expect(revokeURL).toHaveBeenCalledWith("blob:preview-1");
  });
});
