import type { AccessLogEntry } from "@/lib/types";

const MINUTE = 60_000;
const STEPS = [1, 5, 15, 30, 60, 180, 360, 720, 1440, 10_080];
const MAX_BARS = 60;
const MIN_BARS = 45;

export interface Bucket {
  start: number;
  total: number;
  failed: number;
}

export interface RequestHistory {
  minutes: number;
  peak: number;
  buckets: Bucket[];
}

/**
 * Counts requests per minute, or per longer step when they cover more time.
 * `complete` says that nothing older exists, so empty minutes before the first
 * request are real.
 */
export function requestHistory(entries: AccessLogEntry[], complete: boolean): RequestHistory | null {
  const times = entries.map((entry) => Date.parse(entry.time)).filter(Number.isFinite);
  if (times.length === 0) return null;
  const first = Math.min(...times);
  const last = Math.max(...times);
  const barsFor = (minutes: number) => Math.floor(last / (minutes * MINUTE)) - Math.floor(first / (minutes * MINUTE)) + 1;
  const minutes = STEPS.find((step) => barsFor(step) <= MAX_BARS) ?? STEPS[STEPS.length - 1];
  const step = minutes * MINUTE;
  const count = Math.min(complete ? Math.max(barsFor(minutes), MIN_BARS) : barsFor(minutes), MAX_BARS);
  const start = (Math.floor(last / step) - count + 1) * step;
  const buckets = Array.from({ length: count }, (_, index): Bucket => ({ start: start + index * step, total: 0, failed: 0 }));
  for (const entry of entries) {
    const bucket = buckets[Math.floor((Date.parse(entry.time) - start) / step)];
    if (!bucket) continue;
    bucket.total += 1;
    if (entry.status >= 500) bucket.failed += 1;
  }
  return { minutes, peak: Math.max(...buckets.map((bucket) => bucket.total)), buckets };
}

export function stepLabel(minutes: number) {
  if (minutes === 1) return "minute";
  if (minutes < 60) return `${minutes} minutes`;
  if (minutes === 60) return "hour";
  if (minutes < 1440) return `${minutes / 60} hours`;
  return minutes === 1440 ? "day" : "week";
}
