import { LOCALE } from "@/lib/format";

export interface UptimeHour {
  /** Hours since 1970-01-01 UTC. */
  hour: number;
  checks: number;
  failures: number;
  latency_ms: number;
}

export interface UptimeDay {
  start: number;
  checks: number;
  failures: number;
}

const HOUR = 3_600_000;

/** One entry per local day, the last one is today. */
export function uptimeDays(hours: UptimeHour[], days = 30, now = Date.now()): UptimeDay[] {
  const today = new Date(now);
  const result = Array.from({ length: days }, (_, index): UptimeDay => ({
    start: new Date(today.getFullYear(), today.getMonth(), today.getDate() - (days - 1 - index)).getTime(),
    checks: 0,
    failures: 0
  }));
  for (const { hour, checks, failures } of hours) {
    const day = result.findLast((item) => hour * HOUR >= item.start);
    if (!day) continue;
    day.checks += checks;
    day.failures += failures;
  }
  return result;
}

/** Never rounds an outage away: 100% means there was none. */
export function uptimeShare(items: Array<{ checks: number; failures: number }>) {
  const checks = items.reduce((sum, item) => sum + item.checks, 0);
  const failures = items.reduce((sum, item) => sum + item.failures, 0);
  if (checks === 0) return null;
  if (failures === 0) return "100%";
  const share = Math.floor(((checks - failures) / checks) * 10_000) / 100;
  return `${share.toLocaleString(LOCALE, { maximumFractionDigits: 2 })}%`;
}

/** Average answer time over the last day in milliseconds. */
export function answerTime(hours: UptimeHour[], now = Date.now()) {
  const recent = hours.filter((item) => item.hour * HOUR >= now - 24 * HOUR);
  const answered = recent.reduce((sum, item) => sum + item.checks - item.failures, 0);
  return answered === 0 ? null : Math.round(recent.reduce((sum, item) => sum + item.latency_ms, 0) / answered);
}
