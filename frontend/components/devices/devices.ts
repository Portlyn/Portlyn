import { subnetsOf } from "@/components/nodes/nodes";
import type { Tone } from "@/components/ui/status";
import { hasDate } from "@/lib/format";
import type { MeshClient, Node } from "@/lib/types";

const CONNECTED_FOR = 3 * 60_000;

const listOf = (value?: string) => (value ?? "").split(",").filter(Boolean);

export function nodesOf(device: MeshClient, nodes: Node[]) {
  const ids = listOf(device.allowed_node_ids).map(Number);
  return nodes.filter((node) => ids.includes(node.id));
}

/** The chosen networks, or everything its nodes share. */
export function networksOf(device: MeshClient, nodes: Node[]) {
  const chosen = listOf(device.networks);
  return chosen.length > 0 ? chosen : [...new Set(nodesOf(device, nodes).flatMap(subnetsOf))];
}

export function deviceState(outdated: boolean, lastHandshake?: string | null, now = Date.now()): { tone: Tone; text: string } {
  if (outdated) return { tone: "warn", text: "Needs a new config" };
  if (!hasDate(lastHandshake)) return { tone: "off", text: "Not connected yet" };
  return now - new Date(lastHandshake).getTime() < CONNECTED_FOR ? { tone: "ok", text: "Connected" } : { tone: "off", text: "Offline" };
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
