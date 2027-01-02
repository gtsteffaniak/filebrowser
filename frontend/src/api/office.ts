import { notify } from "@/notify/index.ts";
import type { OnlyOfficeConfig, OnlyOfficeRequest } from "@/types/office.ts";
import { getApiPath, getPublicApiPath } from "@/utils/files/url.ts";
import { fetchJSON } from "./utils.ts";

// GET /api/office/config or /public/api/office/config
export async function getOfficeConfig(req: OnlyOfficeRequest): Promise<OnlyOfficeConfig> {
  try {
    const params = {
      path: req.path,
      ...(req.hash && { hash: req.hash }),
      ...(req.source && { source: req.source }),
    };

    const headers: Record<string, string> = {};
    if (req.hash) {
      const sharePassword = localStorage.getItem(`sharepass:${req.hash}`);
      if (sharePassword) {
        headers["X-SHARE-PASSWORD"] = encodeURIComponent(sharePassword);
      }
    }

    const apiPath = req.hash
      ? getPublicApiPath("office/config", params)
      : getApiPath("office/config", params);

    return await fetchJSON<OnlyOfficeConfig>(apiPath, { headers });
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error fetching OnlyOffice configuration");
    throw err;
  }
}
