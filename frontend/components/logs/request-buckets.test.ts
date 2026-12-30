import { describe, expect, it } from "vitest";

import { requestHistory, stepLabel } from "@/components/logs/request-buckets";
import type { AccessLogEntry } from "@/lib/types";

const entry = (time: string, status = 200) => ({ time: `2026-12-30T${time}Z`, status }) as AccessLogEntry;

describe("requestHistory", () => {
  it("counts per minute and marks server errors", () => {
    const history = requestHistory([entry("10:02:10", 502), entry("10:02:01", 404), entry("10:00:59")], false);
    expect(history?.minutes).toBe(1);
    expect(history?.peak).toBe(2);
    expect(history?.buckets.map(({ total, failed }) => [total, failed])).toEqual([
      [1, 0],
      [0, 0],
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
    expect(history?.minutes).toBe(15);
    expect(history?.buckets).toHaveLength(49);
    expect(stepLabel(15)).toBe("15 minutes");
  });

  it("has nothing to show without entries", () => {
    expect(requestHistory([], true)).toBeNull();
  });
});
