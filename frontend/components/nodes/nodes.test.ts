import { describe, expect, it } from "vitest";

import {
  installState,
  isOlder,
  nodeRemedy,
  nodeState,
  nodeUse,
  openTokens,
  parseSubnet,
  plainVersion,
  sharedTwice,
  splitEndpoint
} from "@/components/nodes/nodes";
import type { Node, NodeEnrollmentToken, PortForward, Service } from "@/lib/types";

const now = new Date("2026-12-30T12:00:00Z").getTime();
const node = (values: Partial<Node>) => ({ id: 1, status: "online", tunnel_status: "connected", ...values }) as Node;
const token = (values: Partial<NodeEnrollmentToken>) =>
  ({ active: true, single_use: true, used_at: null, expires_at: "2026-12-31T12:00:00Z", ...values }) as NodeEnrollmentToken;

describe("nodeState", () => {
  it("names the problem", () => {
    expect(nodeState(node({}), now)).toEqual({ tone: "ok", label: "Online" });
    const stale = { tunnel_status: "stale", wg_endpoint: "vpn.example.com:443" } as const;
    expect(nodeState(node({ ...stale, tunnel_problem: "blocked" }), now)).toEqual({ tone: "warn", label: "UDP 443 does not arrive" });
    expect(nodeState(node({ tunnel_status: "inactive", tunnel_problem: "revoked" }), now).label).toBe("Tunnel revoked");
    expect(nodeState(node({ tunnel_status: "inactive" }), now).label).toBe("Online, no tunnel");
    expect(nodeState(node({ status: "offline", last_heartbeat_at: "2026-12-27T12:00:00Z" }), now)).toEqual({
      tone: "bad",
      label: "Offline for 3 days"
    });
    expect(nodeState(node({ status: "offline", last_heartbeat_at: null }), now).label).toBe("Never connected");
  });
});

describe("nodeRemedy", () => {
  it("says what helps", () => {
    const blocked = node({ tunnel_status: "stale", tunnel_problem: "blocked", wg_endpoint: "[2001:db8::1]:51820" });
    expect(nodeRemedy(blocked)).toBe("Open UDP port 51820 on 2001:db8::1, in the firewall and at the provider");
    expect(nodeRemedy(node({ tunnel_status: "inactive", tunnel_problem: "revoked" }))).toBe("Install the node again");
    expect(nodeRemedy(node({}))).toBeNull();
    expect(nodeRemedy(node({ status: "offline", tunnel_status: "stale" }))).toBeNull();
  });
});

describe("installState", () => {
  const created = token({ last_attempt_at: "2026-12-30T11:59:00Z", last_attempt_name: "homeserver", last_attempt_error: "insecure" });

  it("shows why a machine was turned away", () => {
    expect(installState(token({}), undefined, now)).toEqual({ tone: "wait", label: "Waiting for the node" });
    const rejected = installState(created, undefined, now);
    expect(rejected.tone).toBe("bad");
    expect(rejected.label).toMatch(/^homeserver tried at .*, but nodes need the HTTPS address of the dashboard$/);
  });

  it("gives the tunnel a moment before it names the problem", () => {
    const blocked = node({ name: "homeserver", tunnel_status: "provisioned", tunnel_problem: "blocked", wg_endpoint: "vpn.example.com:51820" });
    const used = (at: string) => ({ ...created, used_at: at });
    expect(installState(used("2026-12-30T11:59:50Z"), blocked, now)).toEqual({ tone: "wait", label: "homeserver is connecting" });
    expect(installState(used("2026-12-30T11:58:00Z"), blocked, now)).toEqual({ tone: "warn", label: "homeserver: UDP 51820 does not arrive" });
    expect(installState(used("2026-12-30T11:58:00Z"), node({ name: "homeserver" }), now)).toEqual({ tone: "ok", label: "homeserver is connected" });
  });
});

describe("sharedTwice", () => {
  it("finds networks of other nodes and who gets the traffic", () => {
    const home = node({ id: 2, name: "home" });
    const nodes = [node({ id: 1, name: "office", advertised_subnets: "192.168.1.0/24" }), home, node({ id: 3, name: "lab", advertised_subnets: "10.0.0.0/8" })];
    expect(sharedTwice(home, ["192.168.1.0/24", "10.1.0.0/16"], nodes)).toEqual([
      { network: "192.168.1.0/24", others: ["office"], first: "office" }
    ]);
  });
});

describe("splitEndpoint", () => {
  it("splits host and port", () => {
    expect(splitEndpoint("vpn.example.com:443")).toEqual({ host: "vpn.example.com", port: "443" });
    expect(splitEndpoint("vpn.example.com")).toEqual({ host: "vpn.example.com", port: "51820" });
    expect(splitEndpoint("vpn.example.com", 51900)).toEqual({ host: "vpn.example.com", port: "51900" });
    expect(splitEndpoint("[2001:db8::1]:51821")).toEqual({ host: "2001:db8::1", port: "51821" });
    expect(splitEndpoint()).toEqual({ host: "", port: "51820" });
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
