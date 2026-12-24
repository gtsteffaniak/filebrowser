import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { resourcesApi } from "@/api/index.js";
import { DownloadManager } from "../downloadManager.ts";
import { canPickFolder, downloadInBrowser, downloadToFolder } from "../directDownload.ts";

vi.mock("@/api/index.js", () => ({
  resourcesApi: {
    directDownloadURL: vi.fn((file) => "/download" + file.path),
    fetchDirectDownload: vi.fn(),
    fetchFilesPublic: vi.fn(),
    fetchFiles: vi.fn(),
  },
}));

const a = { name: "a", path: "/a", size: 3, source: "src" };
const b = { ...a, name: "b", path: "/b" };
const folder = { name: "dir", path: "/dir/", type: "directory", source: "src" };
let manager, lifetime, directory, saved, replace, picker;
function start(files, hash = "") {
  return downloadToFolder(files, hash, manager, lifetime.signal, replace);
}

beforeEach(() => {
  manager = new DownloadManager();
  lifetime = new AbortController();
  saved = [];
  replace = vi.fn(() => true);
  directory = {
    getDirectoryHandle: vi.fn(async () => directory),
    getFileHandle: vi.fn(async (name, options) => {
      if (!options?.create && name !== "b") throw new DOMException("", "NotFoundError");
      return {
        createWritable: async () => new WritableStream({
          write(chunk) { saved.push([name, ...chunk]); },
        }),
      };
    }),
  };
  picker = vi.fn(async () => directory);
  vi.stubGlobal("window", { isSecureContext: true, showDirectoryPicker: picker });
  resourcesApi.fetchDirectDownload.mockImplementation(async () => new Response("abc"));
});
afterEach(() => {
  manager.reset();
  vi.unstubAllGlobals();
  vi.resetAllMocks();
});

it("preserves shared folders and skips declined replacements", async () => {
  resourcesApi.fetchFilesPublic.mockResolvedValue({ items: [a, b] });
  replace.mockReturnValue(false);
  await start([folder], "hash");
  await vi.waitFor(() => expect(manager.hasActive()).toBe(false));
  expect(picker).toHaveBeenCalledWith({ mode: "readwrite" });
  expect(directory.getDirectoryHandle).toHaveBeenCalledWith("dir", { create: true });
  expect(resourcesApi.fetchFilesPublic).toHaveBeenCalledWith("/dir/", "hash", "", false, false, true, expect.anything());
  expect(resourcesApi.fetchDirectDownload).toHaveBeenCalledWith(a, "hash", expect.anything());
  expect(replace).toHaveBeenCalledWith("dir/b");
  expect(saved).toEqual([["a", 97, 98, 99]]);
  expect(manager.queue).toMatchObject([{ name: "dir/a", status: "completed", loaded: 3 }]);
});

it.each([true, false])("asks before replacing a file created during the request (%s)", async (accepted) => {
  replace.mockReturnValue(accepted);
  const cancel = vi.fn();
  resourcesApi.fetchDirectDownload.mockImplementation(async () => {
    directory.getFileHandle.mockImplementation(async () => ({
      createWritable: async () => new WritableStream({ write(chunk) { saved.push([...chunk]); } }),
    }));
    return new Response(new ReadableStream({
      start(controller) { controller.enqueue(new Uint8Array([1])); if (accepted) controller.close(); },
      cancel,
    }));
  });
  await start([a]);
  await vi.waitFor(() => expect(manager.hasActive()).toBe(false));
  expect(replace).toHaveBeenCalledExactlyOnceWith("a");
  expect(saved).toEqual(accepted ? [[1]] : []);
  expect(cancel).toHaveBeenCalledTimes(accepted ? 0 : 1);
  expect(manager.queue).toHaveLength(accepted ? 1 : 0);
});

it("continues after a failure and retries only that file in the same folder", async () => {
  resourcesApi.fetchDirectDownload.mockRejectedValueOnce(new Error("offline"));
  await start([a, b]);
  await vi.waitFor(() => expect(manager.hasActive()).toBe(false));
  expect(manager.queue[0].errorDetails).toBe("offline");
  manager.queue[0].retryDirect();
  await vi.waitFor(() => expect(manager.hasActive()).toBe(false));
  expect(saved.map(([name]) => name)).toEqual(["b", "a"]);
  expect(picker).toHaveBeenCalledTimes(1);
});

it("cancels a pending file and aborts an active stream when the dialog closes", async () => {
  const cancel = vi.fn();
  resourcesApi.fetchDirectDownload.mockResolvedValue(new Response(new ReadableStream({ cancel })));
  await start([a, b]);
  manager.cancel(manager.queue[1].id);
  await vi.waitFor(() => expect(directory.getFileHandle).toHaveBeenCalledTimes(3));
  lifetime.abort();
  manager.reset();
  await vi.waitFor(() => expect(cancel).toHaveBeenCalled());
  expect(resourcesApi.fetchDirectDownload).toHaveBeenCalledTimes(1);
  expect(manager.queue).toHaveLength(0);
});

describe("unfinished downloads", () => {
  let files;
  beforeEach(() => {
    files = new Map();
    directory.removeEntry = vi.fn(async (name) => { files.delete(name); });
    directory.getFileHandle = vi.fn(async (name, options) => {
      if (!files.has(name)) {
        if (!options?.create) throw new DOMException("", "NotFoundError");
        files.set(name, "");
      }
      return {
        name,
        getFile: async () => new Blob([files.get(name)]),
        createWritable: async () => new WritableStream({ close() { files.set(name, "new"); } }),
      };
    });
  });
  const broken = () => new Response(new ReadableStream({ pull(controller) { controller.error(new Error("lost")); } }));

  it("removes the empty file so a retry does not ask to replace it", async () => {
    resourcesApi.fetchDirectDownload.mockResolvedValueOnce(broken());
    await start([a]);
    await vi.waitFor(() => expect(manager.queue[0].status).toBe("error"));
    expect(manager.queue[0].errorDetails).toBe("lost");
    expect(files.has("a")).toBe(false);
    manager.queue[0].retryDirect();
    await vi.waitFor(() => expect(manager.queue[0].status).toBe("completed"));
    expect(replace).not.toHaveBeenCalled();
    expect(files.get("a")).toBe("new");
  });

  it("removes the empty file when the download is cancelled", async () => {
    resourcesApi.fetchDirectDownload.mockResolvedValueOnce(new Response(new ReadableStream()));
    await start([a]);
    await vi.waitFor(() => expect(files.has("a")).toBe(true));
    manager.cancel(manager.queue[0].id);
    await vi.waitFor(() => expect(files.has("a")).toBe(false));
  });

  it.each(["", "old"])("keeps a file that existed before the download (content: %j)", async (content) => {
    files.set("a", content);
    resourcesApi.fetchDirectDownload.mockResolvedValueOnce(broken());
    await start([a]);
    await vi.waitFor(() => expect(manager.queue[0].status).toBe("error"));
    expect(directory.removeEntry).not.toHaveBeenCalled();
    expect(files.get("a")).toBe(content);
  });

  it("keeps a created file that something else has written to", async () => {
    resourcesApi.fetchDirectDownload.mockResolvedValueOnce(new Response(new ReadableStream({
      pull(controller) { files.set("a", "other"); controller.error(new Error("lost")); },
    }, { highWaterMark: 0 })));
    await start([a]);
    await vi.waitFor(() => expect(manager.queue[0].status).toBe("error"));
    expect(files.get("a")).toBe("other");
  });
});

it("ignores a picker result after close", async () => {
  const pending = start([a]);
  lifetime.abort();
  await pending;
  expect(manager.queue).toHaveLength(0);
});

it("uses individual browser links on HTTP", () => {
  window.isSecureContext = false;
  expect(canPickFolder()).toBe(false);
  const click = vi.fn();
  vi.stubGlobal("document", { createElement: () => ({ click }) });
  expect(downloadInBrowser([a, b], "")).toEqual([
    { name: "a", href: "/download/a" }, { name: "b", href: "/download/b" },
  ]);
  expect(click).toHaveBeenCalledTimes(2);
});
