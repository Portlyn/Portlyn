import type { AccessLogEntry } from "@/lib/types";

const SECOND = 1000;
const MINUTE = 60;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const STEPS = [1, 2, 5, 10, 30, MINUTE, 5 * MINUTE, 15 * MINUTE, 30 * MINUTE, HOUR, 3 * HOUR, 6 * HOUR, 12 * HOUR, DAY, 7 * DAY];
const MAX_BARS = 60;
const MIN_BARS = 45;

export interface Bucket {
  start: number;
  total: number;
  failed: number;
}

export interface RequestHistory {
  seconds: number;
  peak: number;
  buckets: Bucket[];
}

/**
 * Counts requests per minute, or per longer step when they cover more time.
 * `complete` says that nothing older exists, so empty minutes before the first
 * request are real. Otherwise a busy server may fill the list within seconds,
 * then the steps get shorter.
 */
export function requestHistory(entries: AccessLogEntry[], complete: boolean): RequestHistory | null {
  const times = entries.map((entry) => Date.parse(entry.time)).filter(Number.isFinite);
  if (times.length === 0) return null;
  const first = Math.min(...times);
  const last = Math.max(...times);
  const barsFor = (seconds: number) => Math.floor(last / (seconds * SECOND)) - Math.floor(first / (seconds * SECOND)) + 1;
  const usable = complete ? STEPS.filter((seconds) => seconds >= MINUTE) : STEPS;
  const seconds = usable.find((step) => barsFor(step) <= MAX_BARS) ?? STEPS[STEPS.length - 1];
  const step = seconds * SECOND;
  const count = Math.min(complete ? Math.max(barsFor(seconds), MIN_BARS) : barsFor(seconds), MAX_BARS);
  const start = (Math.floor(last / step) - count + 1) * step;
  const buckets = Array.from({ length: count }, (_, index): Bucket => ({ start: start + index * step, total: 0, failed: 0 }));
  for (const entry of entries) {
    const bucket = buckets[Math.floor((Date.parse(entry.time) - start) / step)];
    if (!bucket) continue;
    bucket.total += 1;
    if (entry.status >= 500) bucket.failed += 1;
  }
  return { seconds, peak: Math.max(...buckets.map((bucket) => bucket.total)), buckets };
}

export function stepLabel(seconds: number) {
  if (seconds === 7 * DAY) return "week";
  const [size, unit] = seconds < MINUTE ? [1, "second"] : seconds < HOUR ? [MINUTE, "minute"] : seconds < DAY ? [HOUR, "hour"] : [DAY, "day"];
  return seconds === size ? unit : `${seconds / size} ${unit}s`;
}
