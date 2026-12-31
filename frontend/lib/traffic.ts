export interface TrafficHour {
  /** Hours since 1970-01-01 UTC. */
  hour: number;
  requests: number;
  errors: number;
  refused: number;
  bytes_in: number;
  bytes_out: number;
}

export interface TrafficTarget {
  id?: number;
  name: string;
  requests: number;
  errors: number;
  refused: number;
  bytes: number;
}

export interface TrafficMonth {
  since: string;
  bytes: number;
  limit_gb: number;
}

export interface Traffic {
  hours: TrafficHour[];
  daily_visitors: number;
  services?: TrafficTarget[];
  ports?: TrafficTarget[];
  countries?: TrafficTarget[];
  month?: TrafficMonth;
}

export interface RefusedAddress {
  address: string;
  count: number;
  last: string;
  service_id?: number;
  service_name?: string;
  device?: string;
  country?: string;
  asn?: number;
  operator?: string;
  blocked: boolean;
  in_tunnel: boolean;
}

const HOUR = 3_600_000;
const GIGABYTE = 1_000_000_000;

export type Period = "1" | "7" | "30";

export const periods: Array<{ value: Period; label: string }> = [
  { value: "1", label: "24 hours" },
  { value: "7", label: "7 days" },
  { value: "30", label: "30 days" }
];

/** Where the bars begin: every hour, every six hours or every day, in local time. */
export function barStarts(period: Period, now = Date.now()) {
  if (period === "1") {
    const last = Math.floor(now / HOUR) * HOUR;
    return Array.from({ length: 24 }, (_, index) => last - (23 - index) * HOUR);
  }
  const today = new Date(now);
  const days = Number(period);
  const perDay = period === "7" ? 4 : 1;
  return Array.from({ length: days * perDay }, (_, index) =>
    new Date(
      today.getFullYear(),
      today.getMonth(),
      today.getDate() - (days - 1 - Math.floor(index / perDay)),
      (index % perDay) * (24 / perDay)
    ).getTime()
  ).filter((start) => start <= now);
}

export function periodQuery(period: Period, now = Date.now()) {
  return `since=${encodeURIComponent(new Date(barStarts(period, now)[0]).toISOString())}`;
}

export interface TrafficBar {
  start: number;
  delivered: number;
  refused: number;
  errors: number;
}

export function trafficBars(hours: TrafficHour[], period: Period, now = Date.now()): TrafficBar[] {
  const bars = barStarts(period, now).map((start): TrafficBar => ({ start, delivered: 0, refused: 0, errors: 0 }));
  for (const item of hours) {
    const bar = bars.findLast((candidate) => item.hour * HOUR >= candidate.start);
    if (!bar) continue;
    bar.delivered += item.requests - item.errors - item.refused;
    bar.refused += item.refused;
    bar.errors += item.errors;
  }
  return bars;
}

export function trafficTotals(hours: TrafficHour[]) {
  const sum = (value: (item: TrafficHour) => number) => hours.reduce((total, item) => total + value(item), 0);
  return {
    requests: sum((item) => item.requests),
    errors: sum((item) => item.errors),
    refused: sum((item) => item.refused),
    bytes: sum((item) => item.bytes_in + item.bytes_out)
  };
}

export function monthUse({ bytes, limit_gb }: TrafficMonth) {
  if (limit_gb <= 0) return null;
  const share = bytes / (limit_gb * GIGABYTE);
  return { percent: Math.floor(share * 100), width: Math.min(share, 1) * 100, tone: share >= 1 ? "bad" : share >= 0.8 ? "warn" : "ok" } as const;
}
