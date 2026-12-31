import type { Tone } from "@/components/ui/status";
import type { NamedNetwork } from "@/lib/types";

export const kindLabels: Record<NamedNetwork["kind"], string> = {
  addresses: "Addresses",
  node: "Public address of a node",
  devices: "All devices of the tunnel"
};

export function networkSubtitle(network: NamedNetwork) {
  return network.kind === "node" ? `Public address of ${network.node_name || "the node"}` : network.kind === "devices" ? kindLabels.devices : undefined;
}

/** What the network contains right now, or why it is empty. */
export function networkState(network: NamedNetwork): { tone: Tone; text: string } {
  const current = network.current.map((prefix) => prefix.replace(/(?<=\.\d+)\/32$|\/128$/, "")).join(", ");
  if (network.kind === "node" && !current) return { tone: "warn", text: "Address not known" };
  if (network.kind === "node" && network.shared_address) return { tone: "warn", text: `${current}, shared with strangers` };
  if (!current) return { tone: "off", text: "No devices" };
  return { tone: "ok", text: current };
}

export interface NetworkDraft {
  name: string;
  kind: NamedNetwork["kind"];
  addresses: string[];
  nodeID: string | null;
}

export function draftOfNetwork(network: NamedNetwork | null): NetworkDraft {
  return {
    name: network?.name ?? "",
    kind: network?.kind ?? "addresses",
    addresses: network?.addresses ?? [],
    nodeID: network?.node_id ? String(network.node_id) : null
  };
}

export function networkProblems(draft: NetworkDraft): Partial<Record<"name" | "addresses" | "node", string>> {
  return {
    ...(/\D/.test(draft.name.trim()) ? {} : { name: draft.name.trim() ? "At least one letter" : "Enter a name" }),
    ...(draft.kind === "addresses" && draft.addresses.length === 0 ? { addresses: "At least one address" } : {}),
    ...(draft.kind === "node" && !draft.nodeID ? { node: "Choose a node" } : {})
  };
}

export function networkPayload(draft: NetworkDraft) {
  return {
    name: draft.name.trim(),
    kind: draft.kind,
    ...(draft.kind === "addresses" ? { addresses: draft.addresses } : {}),
    ...(draft.kind === "node" ? { node_id: Number(draft.nodeID) } : {})
  };
}
