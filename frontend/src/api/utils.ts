import i18n from "@/i18n/index.ts";
import { state } from "@/store/index.ts";
import type { ListingResponse } from "@/types/files.ts";

const defaultRequestTimeoutMs = 5000;

export class HttpError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

export type FetchOptions = Omit<RequestInit, "headers"> & {
  headers?: Record<string, string>;
};

export function requestTimeoutSignal(ms = defaultRequestTimeoutMs): AbortSignal {
  if (typeof AbortSignal !== "undefined" && typeof AbortSignal.timeout === "function") {
    return AbortSignal.timeout(ms);
  }
  const controller = new AbortController();
  setTimeout(() => {
    controller.abort(new DOMException("The operation timed out.", "TimeoutError"));
  }, ms);
  return controller.signal;
}

export async function fetchURL(
  url: string,
  opts?: FetchOptions,
  _auth = true,
): Promise<Response> {
  opts = opts || {};
  opts.headers = opts.headers || {};

  const { headers, ...rest } = opts;

  let res: Response;
  try {
    res = await fetch(url, {
      credentials: 'same-origin', // Ensure cookies are sent with all API requests
      headers: {
        "sessionId": state.sessionId,
        ...headers,
      },
      ...rest,
    });
  } catch (e) {
    // The thrown value can be a DOMException (timeout/abort), a TypeError (network) or anything else.
    const err = e as { name?: string; message?: string } | null;
    let message = err?.message;
    if (err?.name === "TimeoutError" || err?.name === "AbortError") {
      message = i18n.global.t("errors.requestTimedOut");
    } else if (e instanceof TypeError && e.message === "Failed to fetch") {
      message = i18n.global.t("errors.failedToConnectToServer");
    }
    const error = new Error(message);
    error.name = err?.name || error.name;
    throw error;
  }

  // Session JWT renew is handled by utils/auth session keep-alive (not per-request headers).
  if (res.status < 200 || res.status > 299) {
    const body = await res.text();
    throw new HttpError(formatHttpErrorBody(body), res.status);
  }
  return res;
}

/** User-facing message from an API error body or thrown value. */
export function formatHttpError(err: unknown): string {
  if (err instanceof HttpError) return err.message;
  if (err instanceof Error && err.message) return formatHttpErrorBody(err.message);
  if (typeof err === "string" && err.trim()) return err;
  return i18n.global.t("errors.failedToConnectToServer");
}

function formatHttpErrorBody(body: string): string {
  const trimmed = body.trim();
  if (!trimmed.startsWith("{")) return body;
  try {
    const parsed = JSON.parse(trimmed) as { message?: string };
    if (typeof parsed.message === "string" && parsed.message.trim()) return parsed.message;
  } catch {
    // plain text or non-JSON
  }
  return body;
}

export async function fetchJSON<T = unknown>(url: string, opts?: FetchOptions): Promise<T> {
  opts = opts || {};
  if (opts.body && !opts.headers?.["Content-Type"] && !opts.headers?.["content-type"]) {
    opts.headers = {
      "Content-Type": "application/json",
      ...opts.headers,
    };
  }
  const res = await fetchURL(url, opts);
  if (res.status < 300) {
    return res.json() as Promise<T>;
  } else {
    throw new Error(String(res.status));
  }
}

export function adjustedData<T extends ListingResponse>(data: T): T {
  const listing: ListingResponse = data;
  if (listing.type === "directory") {
    const pinnedNames = new Set(listing.pinnedItems || []);
    // Combine folders and files into items
    const combined = [...(listing.folders || []), ...(listing.files || [])];
    listing.items = combined.map((item) => {
      item.source = listing.source
      if (item.isShared === undefined) {
        item.isShared = false;
      }
      item.pinned = pinnedNames.has(item.name);
      if (listing.path === "/") {
        if (item.type === "directory") {
          item.path = `/${item.name}/`
        } else {
          item.path = `/${item.name}`
        }
      } else {
        if (item.type === "directory") {
          item.path = `${listing.path}${item.name}/`
        } else {
          item.path = `${listing.path}${item.name}`
        }
      }
      return item;
    });
    delete listing.pinnedItems;
  }
  if (listing.files) {
    listing.files = []
  }
  if (listing.folders) {
    listing.folders = []
  }
  return data;
}
