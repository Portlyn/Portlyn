import { describe, expect, it } from "vitest";

import { accessOf, accessOptions, deviceState, portsProblem, toAccess } from "@/components/devices/device-access";
import type { MeshClient, Node } from "@/lib/types";

const home = { id: 1, name: "home", advertised_subnets: "192.168.1.0/24,192.168.5.0/24", local_networks: "192.168.9.0/24" } as Node;
const office = { id: 2, name: "office", advertised_subnets: "", local_networks: "10.9.0.0/16" } as Node;
const empty = { id: 3, name: "vps", advertised_subnets: "" } as Node;
const nodes = [home, office, empty];

describe("accessOptions", () => {
  it("offers what nodes share or could share", () => {
    expect(accessOptions(nodes)).toEqual([
      { value: "1 192.168.1.0/24", label: "home, 192.168.1.0/24" },
      { value: "1 192.168.5.0/24", label: "home, 192.168.5.0/24" },
      { value: "2 10.9.0.0/16", label: "office, 10.9.0.0/16" }
    ]);
  });
});

describe("toAccess", () => {
  it("follows the nodes when everything is chosen", () => {
    expect(toAccess(["1 192.168.1.0/24", "1 192.168.5.0/24"], nodes)).toEqual({
      access: { allowed_node_ids: [1], networks: [] },
      share: []
    });
  });

  it("limits the device to a part and shares local networks first", () => {
    expect(toAccess(["1 192.168.5.0/24", "2 10.9.0.0/16"], nodes)).toEqual({
      access: { allowed_node_ids: [1, 2], networks: ["192.168.5.0/24", "10.9.0.0/16"] },
      share: [{ id: 2, networks: ["10.9.0.0/16"] }]
    });
  });
});

describe("accessOf", () => {
  it("reads back what was chosen", () => {
    expect(accessOf({ allowed_node_ids: "1", networks: "" } as MeshClient, nodes)).toEqual(["1 192.168.1.0/24", "1 192.168.5.0/24"]);
    expect(accessOf({ allowed_node_ids: "1", networks: "192.168.5.0/24" } as MeshClient, nodes)).toEqual(["1 192.168.5.0/24"]);
    expect(accessOf({ allowed_node_ids: "3" } as MeshClient, nodes)).toEqual([]);
  });
});

describe("deviceState", () => {
  const now = Date.parse("2026-12-30T12:00:00Z");

  it("puts an outdated config first", () => {
    expect(deviceState({ outdated: true, enabled: true }, "2026-12-30T11:59:00Z", now)).toEqual({ tone: "warn", label: "Needs a new config" });
    expect(deviceState({ outdated: false, enabled: true }, "2026-12-30T11:59:00Z", now)).toEqual({ tone: "ok", label: "Connected" });
    expect(deviceState({ outdated: false, enabled: true }, "2026-12-30T09:00:00Z", now)).toEqual({ tone: "off", label: "Connected 3 hours ago" });
    expect(deviceState({ outdated: false, enabled: true }, null, now).label).toBe("Not connected");
    expect(deviceState({ outdated: true, enabled: false }, "2026-12-30T11:59:00Z", now).label).toBe("Blocked");
  });
});

describe("portsProblem", () => {
  it("accepts ports and ranges", () => {
    expect(portsProblem("")).toBeNull();
    expect(portsProblem("443, 8000-8100")).toBeNull();
    for (const value of ["ssh", "0", "90-80", "70000", "443 80"]) expect(portsProblem(value)).not.toBeNull();
  });
});
