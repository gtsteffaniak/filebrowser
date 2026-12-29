
import type { ActivityChartInterval, ActivityStatsBucket } from "@/types/activity.ts";

export const ACTIVITY_INTERVAL_SECONDS: Record<ActivityChartInterval, number> = {
  minute: 60,
  hour: 3600,
  day: 86400,
};

export const ACTIVITY_INTERVAL_ORDER: readonly ActivityChartInterval[] = ["minute", "hour", "day"];

/** Backend limit: minute buckets for at most 48 hours. */
export const ACTIVITY_MAX_MINUTE_RANGE_SECS = 2 * 86400;

/** Backend limit: hour buckets for at most 90 days. */
export const ACTIVITY_MAX_HOUR_RANGE_SECS = 90 * 86400;

export const DEFAULT_MAX_CHART_BUCKETS = 96;

/** Minimum bar width in CSS pixels before coarsening the interval. */
export const MIN_CHART_BAR_PX = 6;

const DEFAULT_CHART_WIDTH_PX = 960;

export interface ChartBarLayout {
  barPercentage: number;
  categoryPercentage: number;
  barRadius: number;
}

function isChartInterval(value: string): value is ActivityChartInterval {
  return Object.hasOwn(ACTIVITY_INTERVAL_SECONDS, value);
}

function usableChartWidth(widthPx: number | undefined): number {
  return widthPx !== undefined && Number.isFinite(widthPx) && widthPx > 0 ? widthPx : DEFAULT_CHART_WIDTH_PX;
}

export function floorActivityBucket(unixSec: number, interval: ActivityChartInterval): number {
  const step = ACTIVITY_INTERVAL_SECONDS[interval];
  return Math.floor(unixSec / step) * step;
}

/** All bucket start timestamps from range start through range end (inclusive). */
export function generateActivityTimeline(from: number, to: number, interval: ActivityChartInterval): number[] {
  const step = ACTIVITY_INTERVAL_SECONDS[interval];
  const start = floorActivityBucket(from, interval);
  const end = floorActivityBucket(to, interval);
  if (end < start) {
    return [];
  }
  const buckets: number[] = [];
  for (let t = start; t <= end; t += step) {
    buckets.push(t);
  }
  return buckets;
}

/** Clamp the preferred chart interval to what the activity API accepts for this range. */
export function clampActivityChartInterval(interval: string, rangeSecs: number): ActivityChartInterval {
  let resolved = isChartInterval(interval) ? interval : "hour";
  if (resolved === "minute" && rangeSecs > ACTIVITY_MAX_MINUTE_RANGE_SECS) {
    resolved = "hour";
  }
  if (resolved === "hour" && rangeSecs > ACTIVITY_MAX_HOUR_RANGE_SECS) {
    resolved = "day";
  }
  return resolved;
}

/** Whether each chart interval is valid for the given range length. */
export function activityChartIntervalAllowed(rangeSecs: number): Record<ActivityChartInterval, boolean> {
  return {
    minute: rangeSecs <= ACTIVITY_MAX_MINUTE_RANGE_SECS,
    hour: rangeSecs <= ACTIVITY_MAX_HOUR_RANGE_SECS,
    day: true,
  };
}

/** Pick the finest interval at or coarser than preferred that fits maxBuckets. */
export function resolveActivityChartInterval(
  from: number,
  to: number,
  preferred: string,
  maxBuckets: number = DEFAULT_MAX_CHART_BUCKETS,
): ActivityChartInterval {
  const startIdx = ACTIVITY_INTERVAL_ORDER.indexOf(isChartInterval(preferred) ? preferred : "hour");

  for (const interval of ACTIVITY_INTERVAL_ORDER.slice(startIdx)) {
    if (generateActivityTimeline(from, to, interval).length <= maxBuckets) {
      return interval;
    }
  }
  return "day";
}

export function maxChartBucketsForWidth(chartWidthPx?: number): number {
  const width = usableChartWidth(chartWidthPx);
  return Math.max(24, Math.min(120, Math.floor(width / MIN_CHART_BAR_PX)));
}

export function activityBucketLookup(
  buckets: readonly ActivityStatsBucket[],
  seriesKeyFn: (row: ActivityStatsBucket) => string,
): Map<string, number> {
  return new Map(buckets.map((row) => [`${row.bucket}:${seriesKeyFn(row)}`, row.count]));
}

/** Bar sizing for dense vs sparse timelines (Chart.js category scale). */
export function chartBarLayout(bucketCount: number, chartWidthPx?: number): ChartBarLayout {
  const pxPerCategory = usableChartWidth(chartWidthPx) / Math.max(bucketCount, 1);

  if (bucketCount <= 24) {
    return { barPercentage: 0.72, categoryPercentage: 0.82, barRadius: 6 };
  }
  if (bucketCount <= 72) {
    return { barPercentage: 0.88, categoryPercentage: 0.94, barRadius: 4 };
  }
  const barRadius = pxPerCategory >= 6 ? 3 : pxPerCategory >= 3 ? 2 : 0;
  return {
    barPercentage: 1,
    categoryPercentage: 0.98,
    barRadius,
  };
}

export function chartAxisMaxTicks(bucketCount: number): number {
  if (bucketCount <= 12) {
    return bucketCount;
  }
  if (bucketCount <= 48) {
    return 12;
  }
  return 10;
}
