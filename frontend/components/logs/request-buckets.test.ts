import { describe, expect, it } from "vitest";

import { requestHistory, stepLabel } from "@/components/logs/request-buckets";
import type { AccessLogEntry } from "@/lib/types";

const entry = (time: string, status = 200) => ({ time: `2026-12-30T${time}Z`, status }) as AccessLogEntry;

describe("requestHistory", () => {
  it("counts per minute and marks server errors", () => {
    const history = requestHistory([entry("10:52:10", 502), entry("10:52:01", 404), entry("10:00:59")], false);
    expect(history?.seconds).toBe(60);
    expect(history?.peak).toBe(2);
    expect(history?.buckets).toHaveLength(53);
    expect(history?.buckets.filter((bucket) => bucket.total > 0).map(({ total, failed }) => [total, failed])).toEqual([
      [1, 0],
      [2, 1]
    ]);
  });

  it("shows the empty time before the first request only when nothing older exists", () => {
    const entries = [entry("10:02:10")];
    expect(requestHistory(entries, false)?.buckets).toHaveLength(1);
    expect(requestHistory(entries, true)?.buckets).toHaveLength(45);
  });

  it("uses longer steps for longer times", () => {
    const history = requestHistory([entry("10:00:00"), entry("22:00:00")], false);
    expect(history?.seconds).toBe(900);
    expect(history?.buckets).toHaveLength(49);
    expect(stepLabel(900)).toBe("15 minutes");
  });

  it("uses shorter steps when many requests came within seconds", () => {
    const history = requestHistory([entry("10:00:00"), entry("10:01:30")], false);
    expect([history?.seconds, history?.buckets.length]).toEqual([2, 46]);
    expect([1, 2, 60, 3600, 86_400, 604_800].map(stepLabel)).toEqual(["second", "2 seconds", "minute", "hour", "day", "week"]);
  });

  it("has nothing to show without entries", () => {
    expect(requestHistory([], true)).toBeNull();
  });
});
