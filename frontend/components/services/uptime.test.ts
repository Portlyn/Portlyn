import { describe, expect, it } from "vitest";

import { answerTime, type UptimeHour, uptimeDays, uptimeShare } from "@/components/services/uptime";

const now = new Date(2026, 11, 31, 15, 30).getTime();
const at = (day: number, hour: number, checks: number, failures = 0, latency_ms = 0): UptimeHour => ({
  hour: Math.floor(new Date(2026, 11, day, hour).getTime() / 3_600_000),
  checks,
  failures,
  latency_ms
});

describe("uptime", () => {
  it("sums up hours by local day and leaves out what is too old", () => {
    const days = uptimeDays([at(1, 12, 5), at(30, 0, 10, 2), at(30, 23, 10), at(31, 0, 4, 1)], 3, now);
    expect(days.map(({ checks, failures }) => [checks, failures])).toEqual([
      [0, 0],
      [20, 2],
      [4, 1]
    ]);
  });

  it("never rounds an outage away", () => {
    expect(uptimeShare([{ checks: 86_400, failures: 1 }])).toBe("99,99%");
    expect(uptimeShare([{ checks: 10, failures: 0 }])).toBe("100%");
    expect(uptimeShare([{ checks: 0, failures: 0 }])).toBeNull();
  });

  it("averages only answers of the last day", () => {
    expect(answerTime([at(29, 12, 10, 0, 9000), at(31, 14, 10, 5, 100)], now)).toBe(20);
    expect(answerTime([at(31, 14, 5, 5)], now)).toBeNull();
  });
});
