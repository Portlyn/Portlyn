import { expect, it } from "vitest";

import { draftOfNetwork, networkPayload, networkProblems, networkState } from "@/components/networks/networks";
import type { NamedNetwork } from "@/lib/types";

const network = (change: Partial<NamedNetwork>): NamedNetwork => ({
  id: 1,
  name: "Home",
  kind: "node",
  addresses: [],
  node_id: 4,
  node_name: "nas",
  current: ["203.0.113.7/32"],
  shared_address: false,
  used_by: [],
  ...change
});

it("tells when a network is empty or shared", () => {
  expect(networkState(network({}))).toEqual({ tone: "ok", text: "203.0.113.7" });
  expect(networkState(network({ current: [] }))).toEqual({ tone: "warn", text: "Address not known" });
  expect(networkState(network({ shared_address: true })).text).toBe("203.0.113.7, shared with strangers");
  expect(networkState(network({ kind: "devices", current: [] }))).toEqual({ tone: "off", text: "No devices" });
});

it("asks for what the kind needs", () => {
  const draft = draftOfNetwork(null);
  expect(networkProblems(draft)).toEqual({ name: "Enter a name", addresses: "At least one address" });
  expect(networkProblems({ ...draft, name: "12", kind: "node" })).toEqual({ name: "At least one letter", node: "Choose a node" });
  expect(networkProblems({ ...draft, name: "Phones", kind: "devices" })).toEqual({});
});

it("sends only what belongs to the kind", () => {
  const draft = { name: " Home ", kind: "node" as const, addresses: ["10.0.0.0/8"], nodeID: "4" };
  expect(networkPayload(draft)).toEqual({ name: "Home", kind: "node", node_id: 4 });
  expect(networkPayload({ ...draft, kind: "addresses" })).toEqual({ name: "Home", kind: "addresses", addresses: ["10.0.0.0/8"] });
});
