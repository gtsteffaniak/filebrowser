import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { post } from "../resources.ts";
import { renew } from "@/utils/users/auth.ts";
import type { UploadRequest } from "@/types/resources.ts";

vi.mock("@/utils/users/auth.ts", () => ({ renew: vi.fn(), VIEW_REFRESH_BEFORE_MS: 60000 }));
const store = vi.hoisted(() => ({ hash: "" }));
vi.mock("@/store/index.ts", () => ({ getters: { shareHash: () => store.hash }, state: {} }));
vi.mock("@/utils/cache/metadataCache.ts", () => ({ markDirMetadataItemChanged: vi.fn() }));
vi.mock("@/notify/index.ts", () => ({ notify: { showError: vi.fn() } }));
vi.mock("@/utils/files/url.ts", () => ({
  getApiPath: () => "/api/resources",
  getPublicApiPath: () => "/api/public/resources",
}));

class MockXHR {
  static DONE = 4;
  upload = {};
  readyState = 0;
  status = 0;
  onreadystatechange: () => void = () => {};
  onload: () => void = () => {};
  onabort: () => void = () => {};
  open = vi.fn();
  setRequestHeader = vi.fn();
  send = vi.fn();
  responseText = '{"offset":4}';

  done(status: number): void {
    this.readyState = MockXHR.DONE;
    this.status = status;
    this.onreadystatechange();
  }
}

/** The stubbed request behind an upload */
function xhrOf(upload: UploadRequest): MockXHR {
  if (!(upload.xhr instanceof MockXHR)) {
    throw new Error("upload has no request");
  }
  return upload.xhr;
}

beforeEach(() => {
  store.hash = "";
  vi.stubGlobal("XMLHttpRequest", MockXHR);
  vi.stubGlobal("localStorage", { getItem: () => null });
});

afterEach(() => vi.unstubAllGlobals());

const headers = { "X-File-Chunk-Offset": 0 };

describe.each(["", "hash"])("chunk response with share hash '%s'", (hash) => {
  const upload: typeof post = (...args) => {
    store.hash = hash;
    return post(...args);
  };

  it("accepts DONE without load and leaves connection management to the browser", async () => {
    const result = upload("source", "/file", "data", false, undefined, { ...headers });
    const xhr = xhrOf(result);
    expect(xhr.open).toHaveBeenCalledWith("POST", expect.stringContaining("_chunkSeq=0"), true);
    expect(xhr.setRequestHeader).not.toHaveBeenCalledWith("Connection", expect.anything());
    xhr.done(200);
    await expect(result).resolves.toBe(xhr.responseText);
  });

  it("leaves status zero to the abort handler", async () => {
    const result = upload("source", "/file", "data", false, undefined, { ...headers });
    xhrOf(result).done(0);
    xhrOf(result).onabort();
    await expect(result).rejects.toThrow("Upload aborted");
  });

  it("preserves conflicts when only DONE fires", async () => {
    const result = upload("source", "/file", "data", false, undefined, { ...headers });
    xhrOf(result).done(409);
    await expect(result).rejects.toMatchObject({ response: { status: 409 } });
  });
});

it("renews only once when DONE and load both report 401", async () => {
  const result = post("source", "/file", "data", false, undefined, headers);
  const first = xhrOf(result);
  first.done(401);
  first.onload();
  await Promise.resolve();
  expect(renew).toHaveBeenCalledTimes(1);
  expect(xhrOf(result)).not.toBe(first);
  xhrOf(result).done(200);
  await expect(result).resolves.toBe(xhrOf(result).responseText);
});
