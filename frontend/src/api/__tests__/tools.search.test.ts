import { beforeEach, describe, expect, it, vi } from "vitest";
import type { QueryParams } from "@/utils/files/url.ts";

vi.mock("@/notify", () => ({ notify: { showError: vi.fn() } }));
vi.mock("@/utils/files/url.ts", () => ({
  getApiPath: (_path: string, params: QueryParams) => JSON.stringify(params),
}));
vi.mock("../utils", () => ({ fetchURL: vi.fn(), fetchJSON: vi.fn() }));

import { searchFiles } from "../tools.ts";
import { fetchJSON } from "../utils.ts";

function sentParams(): QueryParams {
  return JSON.parse(vi.mocked(fetchJSON).mock.calls[0]?.[0] ?? "{}") as QueryParams;
}

describe("search result limit", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(fetchJSON).mockResolvedValue([]);
  });

  it("passes the selected limit with repeated scopes and terms", async () => {
    await searchFiles(null, ["one", "two"], "", false, {
      limit: 750,
      terms: ["document"],
      perSourceScopes: [{ source: "one", path: "/docs" }, { source: "two", path: "/" }],
    });
    expect(sentParams()).toMatchObject({
      limit: 750, terms: ["document"], scope: ["one:/docs", "two:/"],
    });
  });

  it("leaves quick search at the server default", async () => {
    await searchFiles("/", "one", "document");
    expect(sentParams()).not.toHaveProperty("limit");
  });

  it("preserves the size viewer request", async () => {
    await searchFiles("/", "one", "", true);
    expect(sentParams()).toMatchObject({ largest: true });
    expect(sentParams()).not.toHaveProperty("limit");
  });
});
