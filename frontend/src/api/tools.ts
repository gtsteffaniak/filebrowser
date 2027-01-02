import { notify } from "@/notify/index.ts";
import type {
  ActivityGroupedResponse,
  ActivityListResponse,
  ActivityQueryParams,
  DuplicateFinderResult,
  FileWatchResponse,
  SearchOptions,
  SearchResult,
} from "@/types/tools.ts";
import { getApiPath, type QueryParams } from "@/utils/files/url.ts";
import { fetchJSON, fetchURL } from "./utils.ts";

function toRootedPath(path: string | null | undefined): string {
  const trimmed = path?.trim() || "/";
  return trimmed.startsWith("/") ? trimmed : `/${trimmed}`;
}

function toDirectoryPath(path: string): string {
  return path.endsWith("/") ? path : `${path}/`;
}

// GET /api/tools/search
export async function searchFiles(
  base: string | null,
  sources: string | string[],
  query: string,
  largest = false,
  options: SearchOptions = {},
): Promise<SearchResult[]> {
  const { limit, olderThan, newerThan, useWildcard, termJoin, perSourceScopes, signal, suppressNotify } = options;
  try {
    const params: QueryParams = {
      query: query.trim(),
      limit,
      olderThan,
      newerThan,
    };

    const terms = (options.terms ?? []).map((term) => term.trim()).filter((term) => term !== "");
    if (terms.length > 0) {
      params.terms = terms;
      if (termJoin === "and") {
        params.termJoin = termJoin;
      }
    }
    if (perSourceScopes?.length) {
      params.scope = perSourceScopes.map(({ source, path }) => `${source.trim()}:${toRootedPath(path)}`);
    } else {
      const sourceNames = Array.isArray(sources) ? sources : [sources];
      const basePath = toDirectoryPath(toRootedPath(base));
      params.sources = sourceNames.join(",");
      params.scope = sourceNames.map((name) => `${name.trim()}:${basePath}`);
    }
    if (largest) {
      params.largest = true;
    }
    if (useWildcard) {
      params.useWildcard = true;
    }

    const apiPath = getApiPath("tools/search", params);
    return await fetchJSON<SearchResult[]>(apiPath, signal ? { signal } : undefined);
  } catch (err) {
    // Aborted/superseded searches are expected; don't surface them as errors.
    const aborted = signal?.aborted || (err instanceof Error && err.name === "AbortError");
    if (!aborted && !suppressNotify) {
      notify.showError((err instanceof Error && err.message) || "Error occurred during search");
    }
    throw err;
  }
}

// GET /api/tools/duplicate-finder
export async function duplicateFinder(
  base: string,
  source: string,
  minSizeMb: number,
  useChecksum = false,
): Promise<DuplicateFinderResult> {
  try {
    const apiPath = getApiPath("tools/duplicate-finder", {
      scope: toDirectoryPath(base),
      source,
      minSizeMb,
      ...(useChecksum ? { useChecksum } : {}),
    });
    const data = await fetchJSON<Partial<DuplicateFinderResult> & Pick<DuplicateFinderResult, "groups">>(apiPath);
    return {
      groups: data.groups,
      incomplete: data.incomplete ?? false,
      reason: data.reason ?? "",
    };
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error occurred while finding duplicates");
    throw err;
  }
}

// GET /api/tools/file-watcher
export async function fileWatcherLatencyCheck(): Promise<void> {
  try {
    await fetchURL(getApiPath("tools/file-watcher", { latencyCheck: true }));
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error occurred while checking latency");
    throw err;
  }
}

// GET /api/tools/file-watcher
export async function fileWatcher(source: string, path: string, lines: number): Promise<FileWatchResponse> {
  try {
    return await fetchJSON<FileWatchResponse>(getApiPath("tools/file-watcher", { source, path, lines }));
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error watching files");
    throw err;
  }
}

// GET /api/tools/file-watcher/sse
export function fileWatcherSSE(
  source: string,
  path: string,
  lines: number,
  interval: number,
  onMessage: (event: MessageEvent<string>) => void,
  onError?: (event: Event) => void,
): EventSource {
  try {
    const apiPath = getApiPath("tools/file-watcher/sse", { source, path, lines, interval });
    const eventSource = new EventSource(apiPath);
    eventSource.onmessage = onMessage;
    eventSource.onerror = (event) => {
      eventSource.close();
      onError?.(event);
    };
    return eventSource;
  } catch (err) {
    notify.showError((err instanceof Error && err.message) || "Error establishing file watch connection");
    throw err;
  }
}

function activityPath(path: string, { scope, ...params }: ActivityQueryParams): string {
  return getApiPath(path, { ...params, scope: scope === "all" ? undefined : scope });
}

// GET /api/tools/activity
export function activityList(params: ActivityQueryParams = {}): Promise<ActivityListResponse> {
  return fetchJSON<ActivityListResponse>(activityPath("tools/activity", params));
}

// GET /api/tools/activity/grouped
export function activityGrouped(params: ActivityQueryParams = {}): Promise<ActivityGroupedResponse> {
  return fetchJSON<ActivityGroupedResponse>(activityPath("tools/activity/grouped", params));
}

// GET /api/tools/activity/export
export function activityExportUrl(params: ActivityQueryParams = {}): string {
  return activityPath("tools/activity/export", params);
}
