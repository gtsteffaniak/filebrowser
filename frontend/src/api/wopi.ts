import { notify } from "@/notify/index.ts";
import type { WopiSession } from "@/types/office.ts";
import { getApiPath } from "@/utils/files/url.ts";
import { fetchJSON } from "./utils.ts";

// GET /api/wopi/session: the editor URL and the access token the browser form-posts to it.
export async function getWopiSession(req: { source: string; path: string }): Promise<WopiSession> {
  try {
    const apiPath = getApiPath("wopi/session", { source: req.source, path: req.path });
    return await fetchJSON<WopiSession>(apiPath);
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error opening the document editor");
    throw err;
  }
}
