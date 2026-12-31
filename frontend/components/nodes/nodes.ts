import type { Tone } from "@/components/ui/status";
import { parseSource, type TagParseResult } from "@/lib/access-rules";
import { formatRelative, hasDate } from "@/lib/format";
import type { Node, NodeEnrollmentToken, PortForward, Service } from "@/lib/types";

export function nodeState(node: Node, now = Date.now()): { tone: Tone; label: string } {
  if (node.status === "online") {
    return node.tunnel_status === "connected" ? { tone: "ok", label: "Online" } : { tone: "warn", label: "Online, no tunnel" };
  }
  if (!hasDate(node.last_heartbeat_at)) {
    return { tone: "wait", label: "Never connected" };
  }
  const since = formatRelative(node.last_heartbeat_at, "", now);
  return { tone: "bad", label: since.endsWith(" ago") ? `Offline for ${since.slice(0, -4)}` : "Offline" };
}

function count(amount: number, noun: string) {
  return `${amount} ${noun}${amount === 1 ? "" : "s"}`;
}

export function nodeUse(node: Node, services: Service[], ports: PortForward[]) {
  const own = {
    services: services.filter((service) => service.node_id === node.id),
    ports: ports.filter((port) => port.node_id === node.id)
  };
  const parts = [
    own.services.length > 0 && count(own.services.length, "service"),
    own.ports.length > 0 && count(own.ports.length, "port")
  ].filter(Boolean);
  return { ...own, label: parts.join(", ") || "No services" };
}

export function subnetsOf(node: Node) {
  return (node.advertised_subnets ?? "")
    .split(",")
    .map((part) => part.trim())
    .filter(Boolean);
}

/** A single address becomes a network of its own, the hub only stores networks. */
export function parseSubnet(raw: string): TagParseResult {
  const result = parseSource(raw);
  if ("error" in result || result.value.startsWith("!")) {
    return { error: `${raw.trim()} is not a network such as 192.168.1.0/24` };
  }
  if (result.value.includes("/")) {
    return result;
  }
  return { value: `${result.value}/${result.value.includes(":") ? 128 : 32}` };
}

export function plainVersion(version: string) {
  return version.replace(/^v(?=\d)/, "");
}

export function isOlder(version: string, than?: string) {
  const [a, b] = [version, than ?? ""].map((value) => /^v?(\d+)\.(\d+)\.(\d+)/.exec(value)?.slice(1).map(Number));
  if (!a || !b) {
    return false;
  }
  const index = a.findIndex((part, position) => part !== b[position]);
  return index >= 0 && a[index] < b[index];
}

export function openTokens(tokens: NodeEnrollmentToken[], now = Date.now()) {
  return tokens.filter(
    (token) =>
      token.active && !(token.single_use && token.used_at) && (!token.expires_at || new Date(token.expires_at).getTime() > now)
  );
}
