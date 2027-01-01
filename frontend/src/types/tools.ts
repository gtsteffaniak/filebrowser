import type {
  ActivityChartInterval,
  ActivityEntry,
  ActivityScope,
  ActivitySplitBy,
  ActivityStatsBucket,
} from "./activity.ts";

export interface SearchScope {
  source: string;
  path: string;
}

export interface SearchOptions {
  limit?: number;
  olderThan?: number;
  newerThan?: number;
  useWildcard?: boolean;
  terms?: string[];
  termJoin?: "and" | "or";
  perSourceScopes?: SearchScope[];
  signal?: AbortSignal;
  suppressNotify?: boolean;
}

export interface SearchResult {
  source: string;
  path: string;
  type: string;
  size: number;
  modified?: string;
  created?: string;
  hasPreview: boolean;
}

export interface DuplicateGroup {
  size: number;
  count: number;
  files: SearchResult[];
}

export interface DuplicateFinderResult {
  groups: DuplicateGroup[];
  incomplete: boolean;
  reason: string;
}

export interface FileWatchMetadata {
  name: string;
  size: number;
  type: string;
  modified: string;
}

export interface FileWatchResponse {
  contents?: string;
  isText: boolean;
  metadata?: FileWatchMetadata;
}

export type ActivityQueryParams = {
  from?: number;
  to?: number;
  scope?: ActivityScope;
  eventType?: string;
  username?: string;
  source?: string;
  path?: string;
  pathGlob?: string;
  shareHash?: string;
  page?: number;
  limit?: number;
  interval?: ActivityChartInterval;
  splitBy?: ActivitySplitBy;
  groupBy?: string;
  rows?: string;
};

export interface ActivityListResponse {
  items: ActivityEntry[];
  total: number;
  page: number;
  limit: number;
  totalPages: number;
}

export interface ActivityGroupedResponse {
  buckets: ActivityStatsBucket[];
}
