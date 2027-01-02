import { splitList, subnetsOf } from "@/components/nodes/nodes";
import type { Tone } from "@/components/ui/status";
import { formatRelative, hasDate } from "@/lib/format";
import type { MeshClient, Node } from "@/lib/types";

/** One network behind one node, the smallest thing a device can be allowed into. */
const key = (node: Node, network: string) => `${node.id} ${network}`;

/** Networks of a node, the ones its machine is connected to if it shares none yet. */
function offered(node: Node) {
  const shared = subnetsOf(node);
  return shared.length > 0 ? shared : splitList(node.local_networks);
}

export function accessOptions(nodes: Node[]) {
  return nodes.flatMap((node) => offered(node).map((network) => ({ value: key(node, network), label: `${node.name}, ${network}` })));
}

export function accessOf(device: MeshClient, nodes: Node[]) {
  const ids = splitList(device.allowed_node_ids).map(Number);
  const chosen = splitList(device.networks);
  return nodes
    .filter((node) => ids.includes(node.id))
    .flatMap((node) =>
      subnetsOf(node)
        .filter((network) => chosen.length === 0 || chosen.includes(network))
        .map((network) => key(node, network))
    );
}

export interface DeviceAccess {
  allowed_node_ids: number[];
  /** Empty for everything the nodes share, now and later. */
  networks: string[];
}

/**
 * Turns the selection into what the hub stores, and lists the nodes that have
 * to share their local networks first.
 */
export function toAccess(selected: string[], nodes: Node[]): { access: DeviceAccess; share: Array<{ id: number; networks: string[] }> } {
  const chosen = nodes.flatMap((node) => {
    const networks = offered(node).filter((network) => selected.includes(key(node, network)));
    return networks.length > 0 ? [{ node, networks }] : [];
  });
  const share = chosen.filter(({ node }) => subnetsOf(node).length === 0).map(({ node, networks }) => ({ id: node.id, networks }));
  const everything = chosen.every(({ node, networks }) => subnetsOf(node).every((network) => networks.includes(network)));
  return {
    access: {
      allowed_node_ids: chosen.map(({ node }) => node.id),
      networks: everything ? [] : [...new Set(chosen.flatMap(({ networks }) => networks))]
    },
    share
  };
}

const CONNECTED_MS = 180_000;

export function deviceState(
  { outdated, enabled }: { outdated: boolean; enabled: boolean },
  lastHandshake?: string | null,
  now = Date.now()
): { tone: Tone; label: string } {
  if (!enabled) {
    return { tone: "bad", label: "Blocked" };
  }
  if (outdated) {
    return { tone: "warn", label: "Needs a new config" };
  }
  if (!hasDate(lastHandshake)) {
    return { tone: "wait", label: "Not connected" };
  }
  const since = now - new Date(lastHandshake).getTime();
  return since < CONNECTED_MS ? { tone: "ok", label: "Connected" } : { tone: "off", label: `Connected ${formatRelative(lastHandshake, "", now)}` };
}

export function portsProblem(value: string) {
  for (const part of value.split(",").map((entry) => entry.trim())) {
    if (!part) continue;
    const match = /^(\d{1,5})(?:\s*-\s*(\d{1,5}))?$/.exec(part);
    const first = Number(match?.[1]);
    const last = Number(match?.[2] ?? match?.[1]);
    if (!match || first < 1 || last < first || last > 65_535) return `${part} is not a port like 443 or a range like 8000-8100`;
  }
  return null;
}
