import { describe, expect, it } from "vitest";

import { refusalsOf } from "@/components/overview/refused";
import type { AuditLog, Service } from "@/lib/types";

const services = [{ id: 4, name: "Home Assistant" }] as Service[];
const log = (id: number, action: string, more: Partial<AuditLog>) =>
  ({ id, action, timestamp: `2026-12-30T12:0${id}:00Z`, resource_type: "auth", resource_id: null, details: "{}", ...more }) as AuditLog;

describe("refusalsOf", () => {
  it("names the service or Portlyn itself, the visitor and the reason", () => {
    const items = refusalsOf(
      [
        log(1, "login_failed", { remote_addr: "192.0.2.7", details: '{"email":"root@example.com"}' }),
        log(2, "proxy_access", {
          resource_type: "service",
          resource_id: 4,
          remote_addr: "198.51.100.24",
          details: '{"outcome":"denied","reason":"network_policy"}'
        }),
        log(3, "certificate_failed", {}),
        log(0, "login_failed", { remote_addr: "192.0.2.7", details: '{"email":"root@example.com"}' })
      ],
      services
    );
    expect(items.map(({ title, text, count }) => [title, text, count])).toEqual([
      ["Home Assistant", "198.51.100.24, address or country not allowed", 1],
      ["Portlyn", "root@example.com, 192.0.2.7, wrong password", 2]
    ]);
  });
});
