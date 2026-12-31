import { describe, expect, it } from "vitest";

import {
  byUrgency,
  certificateFor,
  certificateState,
  expiryText,
  servicesUsing
} from "@/components/certificates/certificate-state";
import type { Certificate, Service } from "@/lib/types";

const now = Date.parse("2026-12-30T12:00:00Z");

function certificate(primary_domain: string, days: number | null, more: Partial<Certificate> = {}) {
  return {
    primary_domain,
    status: "issued",
    sans: [],
    expires_at: days === null ? "0001-01-01T00:00:00Z" : new Date(now + days * 86_400_000).toISOString(),
    ...more
  } as unknown as Certificate;
}

const valid = certificate("*.example.com", 61);
const soon = certificate("*.lab.example.com", 12);
const expired = certificate("old.example.com", -2, { status: "failed" });
const failed = certificate("next.example.com", 20, { status: "failed" });
const never = certificate("new.example.com", null, { status: "failed" });
const requested = certificate("later.example.com", null, { status: "pending" });

describe("certificate state", () => {
  it("puts problems before the plain date", () => {
    const states = [valid, soon, expired, failed, never, requested].map((item) => certificateState(item, now));
    expect(states).toEqual(["valid", "soon", "expired", "failed", "failed", "waiting"]);
  });

  it("describes the expiry", () => {
    expect(expiryText(valid, now)).toEqual({ text: "in 61 days" });
    expect(expiryText(expired, now)).toEqual({ text: "Expired 2 days ago, renewal failed", short: "Expired" });
    expect(expiryText(failed, now)).toEqual({ text: "Renewal failed, expires in 20 days", short: "Renewal failed" });
    expect(expiryText(never, now)).toEqual({ text: "Not issued" });
    expect(expiryText(requested, now)).toEqual({ text: "Requested" });
    expect(expiryText({ ...requested, step: "order" }, now)).toEqual({ text: "Being issued" });
  });

  it("sorts the most urgent first", () => {
    expect([valid, requested, soon, failed, expired].sort(byUrgency(now))).toEqual([expired, failed, soon, requested, valid]);
  });
});

describe("coverage", () => {
  it("finds the services behind a wildcard", () => {
    const services = ["media.example.com", "git.lab.example.com", "example.com"].map((hostname) => ({ hostname }) as Service);
    expect(servicesUsing(valid, services).map((item) => item.hostname)).toEqual(["media.example.com"]);
    const withBase = { ...valid, sans: [{ domain_name: "example.com" }] };
    expect(servicesUsing(withBase, services)).toHaveLength(2);
  });

  it("prefers a working certificate and reports the weaker half of a domain", () => {
    const brokenWildcard = certificate("*.example.com", -5);
    expect(certificateFor("example.com", [brokenWildcard, valid], now)).toBe(valid);
    const brokenBase = certificate("example.com", -1);
    expect(certificateFor("example.com", [valid, brokenBase], now)).toBe(brokenBase);
    expect(certificateFor("lab.example.com", [soon, valid], now)).toBe(soon);
    expect(certificateFor("example.org", [valid], now)).toBeUndefined();
  });
});
