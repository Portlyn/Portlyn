import { describe, expect, it } from "vitest";

import { noFilters, requestQuery, withNewer, withOlder } from "@/components/logs/request-search";
import type { AccessLogEntry } from "@/lib/types";

const search = (text: string, more = {}) => requestQuery({ ...noFilters, search: text, ...more });
const entries = (...names: string[]) => names.map((path) => ({ path }) as AccessLogEntry);

describe("requestQuery", () => {
  it("recognises status and address", () => {
    expect(search("")).toEqual({});
    expect(search("4XX")).toEqual({ status: "4xx" });
    expect(search("192.168. 404")).toEqual({ ip: "192.168.", status: "404" });
    expect(search("::1")).toEqual({ ip: "::1" });
    expect(search("lena@example.org")).toEqual({ q: "lena@example.org" });
    expect(search("photos.example.com/albums 502 summer")).toEqual({ q: "photos.example.com/albums summer", status: "502" });
  });

  it("keeps the values of the filter form", () => {
    const until = "2026-12-31T03:00";
    expect(
      search("photos 10.0.0.1", {
        host: "a.example",
        ip: "::1",
        outcome: "refused",
        service: "4",
        method: "POST",
        user: "7",
        device: "3",
        until,
        countries: ["FR", "DE"],
        operators: [3320]
      })
    ).toEqual({
      host: "a.example",
      ip: "::1",
      outcome: "refused",
      service_id: "4",
      method: "POST",
      user_id: "7",
      device_id: "3",
      before: new Date(until).toISOString(),
      country: "FR,DE",
      asn: "3320",
      q: "photos 10.0.0.1"
    });
  });
});

describe("joining pages", () => {
  const current = { items: entries("/2", "/1"), enabled: true, next: "older", newest: "b" };

  it("puts new requests on top and still knows where older ones continue", () => {
    expect(withNewer(current, { items: entries("/3"), enabled: true, newest: "c" })).toEqual({
      items: entries("/3", "/2", "/1"),
      enabled: true,
      next: "older",
      newest: "c"
    });
  });

  it("starts over when requests in between would be missing", () => {
    const page = { items: entries("/9", "/8"), enabled: true, next: "gap", newest: "z" };
    expect(withNewer(current, page)).toBe(page);
  });

  it("adds older ones below without forgetting the newest", () => {
    expect(withOlder(current, { items: entries("/0"), enabled: true, newest: "later" })).toEqual({
      items: entries("/2", "/1", "/0"),
      enabled: true,
      next: undefined,
      reached: undefined,
      newest: "b"
    });
  });
});
