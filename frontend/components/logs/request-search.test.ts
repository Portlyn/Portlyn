import { describe, expect, it } from "vitest";

import { joinPages, mergeEntries, noFilters, requestQueries } from "@/components/logs/request-search";
import type { AccessLogEntry } from "@/lib/types";

const search = (text: string, more = {}) => requestQueries({ ...noFilters, search: text, ...more });
const entry = (time: string, request_id = time) => ({ time, request_id, host: "a.example", path: "/" }) as AccessLogEntry;

describe("requestQueries", () => {
  it("recognises status, address and path", () => {
    expect(search("")).toEqual([{}]);
    expect(search("4XX")).toEqual([{ status: "4xx" }]);
    expect(search("192.168. 404")).toEqual([{ ip: "192.168.", status: "404" }]);
    expect(search("::1")).toEqual([{ ip: "::1" }]);
    expect(search("/login")).toEqual([{ q: "/login" }]);
    expect(search("lena@example.org")).toEqual([{ q: "lena@example.org" }]);
  });

  it("looks for a word in host and path", () => {
    expect(search("photos")).toEqual([{ q: "photos" }, { host: "photos" }]);
    expect(search("photos /api")).toEqual([{ q: "photos /api" }, { host: "photos", q: "/api" }]);
    expect(search("a.example/api")).toEqual([{ q: "a.example/api" }, { host: "a.example", q: "/api" }]);
  });

  it("filters by country and operator", () => {
    expect(search("/api", { countries: ["FR", "DE"], operators: [3320] })).toEqual([{ country: "FR,DE", asn: "3320", q: "/api" }]);
  });

  it("keeps the values of the filter form", () => {
    expect(search("photos 10.0.0.1", { host: "a.example", ip: "::1", outcome: "denied", service: "4" })).toEqual([
      { host: "a.example", ip: "::1", outcome: "denied", service_id: "4", q: "photos 10.0.0.1" }
    ]);
  });
});

describe("joining pages", () => {
  const a = entry("2026-12-30T10:00:03Z");
  const b = entry("2026-12-30T10:00:02.33Z");
  const c = entry("2026-12-30T10:00:02.329Z");
  const d = entry("2026-12-30T10:00:01Z");

  it("sorts by time and drops duplicates", () => {
    expect(mergeEntries([c, a], [b, a])).toEqual([a, b, c]);
  });

  it("holds back what an unfinished query may still add to", () => {
    expect(joinPages([[a, c], [d]], 2)).toEqual({ items: [a, c], more: true });
    expect(joinPages([[a], [d]], 2)).toEqual({ items: [a, d], more: false });
  });
});
