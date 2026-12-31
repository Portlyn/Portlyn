import { describe, expect, it } from "vitest";

import { problemsOf } from "@/components/system/problems";
import type { Certificate, Node, SystemOverview } from "@/lib/types";

const now = Date.parse("2026-12-30T12:00:00Z");
const certificate = (id: number, expires_at: string, more: Partial<Certificate> = {}) =>
  ({ id, primary_domain: `${id}.example`, status: "expiring_soon", last_error: "", is_auto_renew: true, expires_at, ...more }) as Certificate;

function overview(warnings: Partial<SystemOverview["warnings"]>, health: Partial<SystemOverview["health"]> = {}) {
  return {
    warnings: { expiring_certificates: [], failed_certificates: [], offline_nodes: [], risky_services: [], config: [], ...warnings },
    health: { readyz: [], services: [], cluster: [], ...health }
  } as unknown as SystemOverview;
}

describe("problemsOf", () => {
  it("lists a certificate that failed and expired once", () => {
    const broken = certificate(3, "2026-12-28T12:00:00Z", { last_error: "no DNS record" });
    const problems = problemsOf(
      overview({
        expiring_certificates: [certificate(2, "2027-01-11T12:00:00Z"), broken],
        failed_certificates: [{ ...broken, status: "failed" }]
      }),
      now
    );
    expect(problems.map(({ tone, title, text }) => [tone, title, text])).toEqual([
      ["bad", "Certificate for 3.example has expired", "no DNS record"],
      ["warn", "Certificate for 2.example expires in 12 days", "Not renewed yet"]
    ]);
  });

  it("does not repeat offline nodes and leaves out what is not a problem", () => {
    const node = { id: 1, name: "garage-pi", last_heartbeat_at: null, last_heartbeat_error: "" } as Node;
    const condition = { scope: "cluster", level: "warn", summary: "1 node(s) offline", checked_at: "" };
    const problems = problemsOf(
      overview(
        { offline_nodes: [node], config: [{ code: "admin_mfa_required", message: "Admin MFA enforcement is enabled." }] },
        { cluster: [{ ...condition, name: "nodes", reason: "offline_nodes" }] }
      ),
      now
    );
    expect(problems.map((item) => item.title)).toEqual(["garage-pi has not connected yet"]);
  });

  it("names services that nobody can open without the country database", () => {
    const problems = problemsOf(
      overview({
        config: [
          { code: "country_database_outdated", message: "", built_at: "2026-11-01T12:00:00Z" },
          { code: "country_database_missing", message: "", names: ["Photos", "Notes", "Minecraft", "Wiki"] }
        ]
      }),
      now
    );
    expect(problems.map(({ tone, title, text, href }) => [tone, title, text, href])).toEqual([
      ["bad", "Photos, Notes, Minecraft and 1 more cannot be opened from the internet", "The country database is not loaded", "/settings?area=network"],
      ["warn", "The country database is out of date", "Last update 59 days ago", "/settings?area=network"]
    ]);
  });

  it("says what to do when all visitors have the same address", () => {
    const [problem] = problemsOf(overview({ config: [{ code: "visitors_hidden_by_container", message: "", address: "172.17.0.1" }] }), now);
    expect(problem).toMatchObject({ tone: "warn", title: "All visitors seem to come from 172.17.0.1", area: "Server" });
    expect(problem.text).toContain("host networking");
  });

  it("does not complain about services that are public on purpose", () => {
    const service = { domain_name: "", path: "/", access_mode: "public", access_method: "session", risk_score: "high", use_group_policy: false } as const;
    const problems = problemsOf(
      overview({
        risky_services: [
          { ...service, id: 1, name: "Blog", reasons: ["public access"] },
          { ...service, id: 2, name: "pgAdmin", reasons: ["public access", "admin-like target"] },
          { ...service, id: 3, name: "Paperless", access_mode: "authenticated", reasons: ["email code access", "email code without smtp/otp"] }
        ]
      }),
      now
    );
    expect(problems.map((item) => item.title)).toEqual(["pgAdmin is open to everyone", "Nobody can open Paperless"]);
  });
});
