import { describe, expect, it } from "vitest";

import { barStarts, monthUse, periodQuery, type TrafficHour, trafficBars, trafficTotals } from "@/lib/traffic";

const HOUR = 3_600_000;
const now = new Date(2026, 11, 31, 10, 20).getTime();
const at = (time: number, requests: number, errors = 0, refused = 0): TrafficHour => ({
  hour: Math.floor(time / HOUR),
  requests,
  errors,
  refused,
  bytes_in: 10,
  bytes_out: 100
});

describe("traffic", () => {
  it("has one bar per hour, quarter of a day or day", () => {
    expect(barStarts("1", now)).toHaveLength(24);
    expect(barStarts("1", now).at(-1)).toBe(new Date(2026, 11, 31, 10).getTime());
    expect(barStarts("7", now)[0]).toBe(new Date(2026, 11, 25).getTime());
    expect(barStarts("7", now).at(-1)).toBe(new Date(2026, 11, 31, 6).getTime());
    expect(barStarts("30", now)).toHaveLength(30);
    expect(barStarts("30", now)[0]).toBe(new Date(2026, 11, 2).getTime());
  });

  it("asks for exactly what the bars show", () => {
    expect(periodQuery("30", now)).toBe(`since=${encodeURIComponent(new Date(2026, 11, 2).toISOString())}`);
  });

  it("puts every hour into its bar and nothing twice", () => {
    const hours = [at(now, 10, 2, 3), at(now - HOUR, 4), at(now - 48 * HOUR, 7)];
    const day = trafficBars(hours, "1", now);
    expect(day.at(-1)).toMatchObject({ delivered: 5, errors: 2, refused: 3 });
    expect(day.at(-2)?.delivered).toBe(4);
    expect(day.reduce((sum, bar) => sum + bar.delivered, 0)).toBe(9);
    expect(trafficBars(hours, "7", now).reduce((sum, bar) => sum + bar.delivered, 0)).toBe(16);
  });

  it("adds everything up", () => {
    expect(trafficTotals([at(now, 10, 2, 3), at(now, 1)])).toEqual({ requests: 11, errors: 2, refused: 3, bytes: 220 });
  });

  it("warns at 80 and 100 percent and never rounds up to them", () => {
    const use = (gigabytes: number, limit_gb = 100) => monthUse({ since: "", bytes: gigabytes * 1e9, limit_gb });
    expect(use(50, 0)).toBeNull();
    expect(use(79.9)).toMatchObject({ percent: 79, tone: "ok" });
    expect(use(80)).toMatchObject({ percent: 80, tone: "warn" });
    expect(use(99.9)).toMatchObject({ percent: 99, tone: "warn" });
    expect(use(250)).toMatchObject({ percent: 250, width: 100, tone: "bad" });
  });
});
