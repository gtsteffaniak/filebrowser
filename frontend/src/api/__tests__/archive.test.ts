import { beforeEach, describe, expect, it, vi } from "vitest";
import type { EncodingPreview } from "@/types/archive.ts";
import { unarchive } from "../archive.ts";
import type { fetchURL } from "../utils.ts";

const { fetchMock } = vi.hoisted(() => ({ fetchMock: vi.fn<typeof fetchURL>() }));
vi.mock("../utils.ts", () => ({ fetchURL: fetchMock }));
vi.mock("@/utils/files/url.ts", () => ({ getApiPath: (path: string) => `/api/${path}` }));
vi.mock("@/notify/index.ts", () => ({ notify: { showError: vi.fn() } }));

const respond = (data: object) => fetchMock.mockResolvedValue(new Response(JSON.stringify(data)));
const sentBody = (): object => JSON.parse(String(fetchMock.mock.calls[0]?.[1]?.body)) as object;

describe("ZIP encoding requests", () => {
  beforeEach(() => {
    fetchMock.mockReset();
  });
  it("inspects without forwarding deletion even when requested", async () => {
    const preview: EncodingPreview = { suggested: "cp932", candidates: [{ encoding: "cp932", names: ["テスト.txt"] }] };
    respond(preview);
    expect(await unarchive({ fromSource: "media", path: "/test.zip", destination: "/", preview: true, deleteAfter: true })).toEqual(preview);
    expect(sentBody()).toEqual({ fromSource: "media", path: "/test.zip", destination: "/", preview: true });
  });
  it("sends the encoding selected in the preview when extracting", async () => {
    respond({ path: "/out" });
    await unarchive({ fromSource: "media", toSource: "other", path: "/test.zip", destination: "/out", filenameEncoding: "cp932", deleteAfter: true });
    expect(sentBody()).toEqual({ fromSource: "media", toSource: "other", path: "/test.zip", destination: "/out", filenameEncoding: "cp932", deleteAfter: true });
  });
});
