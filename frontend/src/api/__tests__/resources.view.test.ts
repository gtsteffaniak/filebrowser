import { describe, expect, it, vi } from "vitest";

vi.mock("@/utils/config/constants", () => ({
  globalVars: {
    baseURL: "/",
    externalUrl: "",
  },
}));

const share = vi.hoisted(() => ({ hash: "" }));

vi.mock("@/store", () => ({
  getters: { isShare: () => false, shareHash: () => share.hash },
  state: {
    sessionId: "test-session",
    shareInfo: { subPath: "", hash: "", token: "" },
    req: { parentDirItems: [{ name: "app.js", viewToken: "sibling-view-token" }] },
  },
}));

vi.mock("@/api/media", () => ({
  getStreamURL: (_source: string, path: string, viewToken: string) =>
    `http://localhost/api/media/stream?file=${encodeURIComponent(path)}&viewToken=${viewToken}`,
}));

import { getViewURL, getOpenFileURL } from "@/api/resources.ts";

describe(getViewURL, () => {
  it("routes audio to media stream with viewToken", () => {
    const url = getViewURL(
      "src",
      "/music/song.mp3",
      "view-tok",
      false,
      "audio/mpeg",
    );
    expect(url).toContain("/api/media/stream");
    expect(url).toContain("viewToken=view-tok");
  });

  it("routes documents to resources view with viewToken", () => {
    const url = getViewURL(
      "src",
      "/docs/readme.txt",
      "view-tok",
      false,
      "text/plain",
    );
    expect(url).toContain("/api/resources/view");
    expect(url).toContain("viewToken=view-tok");
  });

  it("returns null without viewToken when fallback disabled", () => {
    expect(getViewURL("src", "/a.txt", null, false, "text/plain")).toBeNull();
  });
});

describe(getOpenFileURL, () => {
  it("uses the public API inside a share", () => {
    share.hash = "abc";
    const url = getOpenFileURL(undefined, "/a.txt");
    share.hash = "";
    expect(url).toContain("/public/api/resources/download?hash=abc");
  });

  it("returns null for media files", () => {
    expect(getOpenFileURL("src", "/video/clip.mp4")).toBeNull();
    expect(getOpenFileURL("src", "/music/song.mp3")).toBeNull();
  });
});
