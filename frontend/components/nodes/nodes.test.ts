import { describe, expect, it } from "vitest";

import { installCommand } from "@/components/nodes/install-command";
import { isOlder, nodeState, nodeUse, openTokens, parseSubnet, plainVersion } from "@/components/nodes/nodes";
import type { Node, NodeEnrollmentToken, PortForward, Service } from "@/lib/types";

const now = new Date("2026-12-30T12:00:00Z").getTime();
const node = (values: Partial<Node>) => ({ id: 1, status: "online", tunnel_status: "connected", ...values }) as Node;
const token = (values: Partial<NodeEnrollmentToken>) =>
  ({ active: true, single_use: true, used_at: null, expires_at: "2026-12-31T12:00:00Z", ...values }) as NodeEnrollmentToken;

describe("nodeState", () => {
  it("names the problem", () => {
    expect(nodeState(node({}), now)).toEqual({ tone: "ok", label: "Online" });
    expect(nodeState(node({ tunnel_status: "stale" }), now).label).toBe("Online, no tunnel");
    expect(nodeState(node({ status: "offline", last_heartbeat_at: "2026-12-27T12:00:00Z" }), now)).toEqual({
      tone: "bad",
      label: "Offline for 3 days"
    });
    expect(nodeState(node({ status: "offline", last_heartbeat_at: null }), now).label).toBe("Never connected");
  });
});

describe("nodeUse", () => {
  it("counts services and ports of the node", () => {
    const services = [{ node_id: 1 }, { node_id: 2 }] as Service[];
    const ports = [{ node_id: 1 }, { node_id: 1 }, { node_id: null }] as PortForward[];
    expect(nodeUse(node({}), services, ports).label).toBe("1 service, 2 ports");
    expect(nodeUse(node({ id: 2 }), services, ports).label).toBe("1 service");
    expect(nodeUse(node({ id: 3 }), services, ports).label).toBe("No services");
  });
});

describe("parseSubnet", () => {
  it("accepts networks and single addresses", () => {
    expect(parseSubnet("192.168.1.0/24")).toEqual({ value: "192.168.1.0/24" });
    expect(parseSubnet("192.168.1.5")).toEqual({ value: "192.168.1.5/32" });
    expect(parseSubnet("fd00::1")).toEqual({ value: "fd00::1/128" });
    expect(parseSubnet("!10.0.0.0/8")).toHaveProperty("error");
    expect(parseSubnet("home")).toHaveProperty("error");
  });
});

describe("versions", () => {
  it("compares releases only", () => {
    expect(plainVersion("v1.7.1")).toBe("1.7.1");
    expect(isOlder("v1.5.1", "1.7.1")).toBe(true);
    expect(isOlder("1.10.0", "v1.9.9")).toBe(false);
    expect(isOlder("1.7.1", "1.7.1")).toBe(false);
    expect(isOlder("1.5.1", "dev")).toBe(false);
    expect(isOlder("1.5.1")).toBe(false);
  });
});

describe("openTokens", () => {
  it("keeps every token that still lets a node in", () => {
    const usedOnce = token({ active: false, used_at: "2026-12-30T10:00:00Z" });
    const expired = token({ expires_at: "2026-12-29T12:00:00Z" });
    const several = token({ single_use: false, expires_at: null });
    expect(openTokens([token({}), usedOnce, expired, several], now)).toEqual([token({}), several]);
  });
});

describe("installCommand", () => {
  it("quotes the values for the shell in use", () => {
    expect(installCommand("script", "https://hub.example", "ABC", "it's home")).toBe(
      `curl -fsSL 'https://hub.example/install.sh' | sudo sh -s -- --token 'ABC' --name 'it'"'"'s home'`
    );
    expect(installCommand("windows", "https://hub.example", "ABC", "it's home")).toContain("--name 'it''s home'");
  });

  it("hands Docker over only when asked to", () => {
    expect(installCommand("script", "https://hub.example", "ABC")).not.toContain("--docker");
    expect(installCommand("docker", "https://hub.example", "ABC")).not.toContain("docker.sock");
    expect(installCommand("script", "https://hub.example", "ABC", undefined, true)).toContain("--docker");
    expect(installCommand("docker", "https://hub.example", "ABC", undefined, true)).toContain("-v /var/run/docker.sock:/var/run/docker.sock");
  });

  it("falls back to the hostname", () => {
    expect(installCommand("script", "https://hub.example", "ABC")).not.toContain("--name");
    expect(installCommand("docker", "https://hub.example", "ABC")).toContain('--name "$(hostname)"');
  });
});
