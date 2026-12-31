import { describe, expect, it } from "vitest";

import { deviceState, networksOf, portsProblem } from "@/components/devices/devices";
import type { MeshClient, Node } from "@/lib/types";

const nodes = [
  { id: 1, name: "home", advertised_subnets: "192.168.1.0/24,192.168.5.0/24" },
  { id: 2, name: "office", advertised_subnets: "10.9.0.0/16" }
] as Node[];

describe("networksOf", () => {
  it("prefers the chosen networks and leaves out other nodes", () => {
    expect(networksOf({ allowed_node_ids: "1" } as MeshClient, nodes)).toEqual(["192.168.1.0/24", "192.168.5.0/24"]);
    expect(networksOf({ allowed_node_ids: "1", networks: "192.168.5.0/24" } as MeshClient, nodes)).toEqual(["192.168.5.0/24"]);
    expect(networksOf({} as MeshClient, nodes)).toEqual([]);
  });
});

describe("deviceState", () => {
  const now = Date.parse("2026-12-31T12:00:00Z");
  it("tells connected from offline", () => {
    expect(deviceState(false, "2026-12-31T11:58:00Z", now).text).toBe("Connected");
    expect(deviceState(false, "2026-12-31T11:50:00Z", now).text).toBe("Offline");
    expect(deviceState(false, null, now).text).toBe("Not connected yet");
    expect(deviceState(true, "2026-12-31T11:58:00Z", now).text).toBe("Needs a new config");
  });
});

describe("portsProblem", () => {
  it("accepts ports and ranges", () => {
    expect(portsProblem("")).toBeNull();
    expect(portsProblem("443, 8000-8100")).toBeNull();
    for (const value of ["ssh", "0", "90-80", "70000", "443 80"]) expect(portsProblem(value)).not.toBeNull();
  });
});
