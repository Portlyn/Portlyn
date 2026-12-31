import { describe, expect, it } from "vitest";

import { formatNumber, formatRelative, sentence } from "@/lib/format";

const now = Date.parse("2026-12-30T12:00:00Z");
const after = (ms: number) => new Date(now + ms).toISOString();
const HOUR = 3_600_000;
const DAY = 24 * HOUR;

describe("formatRelative", () => {
  it("picks a unit that fits", () => {
    const cases: Array<[number, string]> = [
      [10_000, "just now"],
      [-5 * 60_000, "5 minutes ago"],
      [47 * HOUR, "in 47 hours"],
      [12 * DAY - HOUR, "in 12 days"],
      [-2 * DAY, "2 days ago"],
      [365 * DAY, "in 12 months"],
      [3650 * DAY, "in 10 years"]
    ];
    for (const [ms, text] of cases) {
      expect(formatRelative(after(ms), "Never", now)).toBe(text);
    }
  });

  it("uses the fallback without a real date", () => {
    expect(formatRelative(null)).toBe("Never");
    expect(formatRelative("0001-01-01T00:00:00Z", "Not issued")).toBe("Not issued");
  });
});

describe("English", () => {
  it("writes numbers and messages like the rest of the page", () => {
    expect(formatNumber(10056.5)).toBe("10,056.5");
    expect(sentence('port is already used by "Satisfactory"')).toBe('Port is already used by "Satisfactory".');
    expect(sentence("Is it on?")).toBe("Is it on?");
  });
});
