import { Blob as NodeBlob } from "node:buffer";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { post, postPublic } from "./resources.js";
import { renew } from "@/utils/auth.js";

vi.mock("@/utils/auth.js", () => ({ renew: vi.fn(), VIEW_REFRESH_BEFORE_MS: 60000 }));
vi.mock("@/store/index.ts", () => ({ getters: { isShare: () => false }, state: {} }));
vi.mock("@/utils/cache/metadataCache.ts", () => ({ markDirMetadataItemChanged: vi.fn() }));
vi.mock("@/notify/index.ts", () => ({ notify: { showError: vi.fn() } }));
vi.mock("@/utils/url.js", () => ({
  getApiPath: () => "/api/resources",
  getPublicApiPath: () => "/api/public/resources",
}));

class MockXHR {
  static DONE = 4;
  upload = {};
  open = vi.fn();
  setRequestHeader = vi.fn();
  send = vi.fn();
  responseText = '{"offset":4}';

  done(status) {
    this.readyState = MockXHR.DONE;
    this.status = status;
    this.onreadystatechange();
  }
}

beforeEach(() => {
  vi.stubGlobal("XMLHttpRequest", MockXHR);
  // jsdom's Blob cannot be read by Node's Response.
  vi.stubGlobal("Blob", NodeBlob);
  vi.stubGlobal("localStorage", { getItem: () => null });
});

afterEach(() => vi.unstubAllGlobals());

const headers = { "X-File-Chunk-Offset": 0 };

describe.each([post, postPublic])("%s chunk response", (upload) => {
  it("accepts DONE without load and leaves connection management to the browser", async () => {
    const result = upload("source", "/file", "data", false, undefined, { ...headers });
    const xhr = result.xhr;
    expect(xhr.open).toHaveBeenCalledWith("POST", expect.stringContaining("_chunkSeq=0"), true);
    expect(xhr.setRequestHeader).not.toHaveBeenCalledWith("Connection", expect.anything());
    xhr.done(200);
    await expect(result).resolves.toBe(xhr.responseText);
  });

  it("leaves status zero to the abort handler", async () => {
    const result = upload("source", "/file", "data", false, undefined, { ...headers });
    result.xhr.done(0);
    result.xhr.onabort();
    await expect(result).rejects.toThrow("Upload aborted");
  });

  it("preserves conflicts when only DONE fires", async () => {
    const result = upload("source", "/file", "data", false, undefined, { ...headers });
    result.xhr.done(409);
    await expect(result).rejects.toMatchObject({ response: { status: 409 } });
  });
});

it("renews only once when DONE and load both report 401", async () => {
  const result = post("source", "/file", "data", false, undefined, headers);
  const first = result.xhr;
  first.done(401);
  first.onload();
  await Promise.resolve();
  expect(renew).toHaveBeenCalledTimes(1);
  expect(result.xhr).not.toBe(first);
  result.xhr.done(200);
  await expect(result).resolves.toBe(result.xhr.responseText);
});

describe.each([post, postPublic])("%s chunk body", (upload) => {
  it("sends a copy of a file slice, wrapped in a Blob", async () => {
    const chunk = new Blob(["0123456789"]).slice(2, 6);
    const result = upload("source", "/file", chunk, false, undefined, { ...headers });
    const { xhr } = result;
    await vi.waitFor(() => expect(xhr.send).toHaveBeenCalledTimes(1));
    const [body] = xhr.send.mock.calls[0];
    // Safari stalls on both the original slice and a bare ArrayBuffer.
    expect(body).toBeInstanceOf(Blob);
    expect(body).not.toBe(chunk);
    expect(await body.text()).toBe("2345");
    xhr.done(200);
    await expect(result).resolves.toBe(xhr.responseText);
  });

  it("does not send a chunk aborted while it is being read", async () => {
    const chunk = new Blob(["0123456789"]).slice(2, 6);
    const result = upload("source", "/file", chunk, false, undefined, { ...headers });
    result.xhr.abort = vi.fn();
    result.abort();
    await expect(result).rejects.toThrow("Upload aborted");
    expect(result.xhr.send).not.toHaveBeenCalled();
  });

  it("sends a small whole file from memory too", async () => {
    const file = new Blob(["0123456789"]);
    const { xhr } = upload("source", "/file", file, false, undefined, {});
    await vi.waitFor(() => expect(xhr.send).toHaveBeenCalledTimes(1));
    const [body] = xhr.send.mock.calls[0];
    expect(body).toBeInstanceOf(Blob);
    expect(body).not.toBe(file);
    expect(await body.text()).toBe("0123456789");
  });

  it("sends a large whole file as it is, without reading it into memory", () => {
    const file = new Blob(["0123456789"]);
    Object.defineProperty(file, "size", { value: 64 * 1024 * 1024 + 1 });
    const { xhr } = upload("source", "/file", file, false, undefined, {});
    expect(xhr.send).toHaveBeenCalledWith(file);
  });
});
