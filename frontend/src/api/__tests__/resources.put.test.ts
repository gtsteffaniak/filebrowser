import { beforeEach, describe, expect, it, vi } from "vitest";
import { notify } from "@/notify/index.ts";
import { put } from "../resources.ts";

vi.mock("@/store/index.ts", () => ({ getters: { isShare: () => false, shareHash: () => "" }, state: { sessionId: "test-session" } }));
vi.mock("@/notify/index.ts", () => ({ notify: { showError: vi.fn() } }));
vi.mock("@/utils/files/url.ts", () => ({ getApiPath: () => "/api/resources" }));

beforeEach(() => {
  vi.clearAllMocks();
});

describe(put, () => {
  it.each([
    ['{"status":403,"message":"source is read-only"}', "403: source is read-only"],
    ["gateway timeout", "gateway timeout"],
  ])("reports the failure body %s as %s", async (body, message) => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(body, { status: 403 })));

    await expect(put("source", "/file.txt", "data")).rejects.toMatchObject({ message, status: 403 });
    expect(notify.showError).toHaveBeenCalledWith(message);
    vi.unstubAllGlobals();
  });
});
