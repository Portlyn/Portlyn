import type { Tone } from "@/components/ui/status";
import { parseSource, type TagParseResult } from "@/lib/access-rules";
import { formatRelative, hasDate, LOCALE } from "@/lib/format";
import type { Node, NodeEnrollmentToken, PortForward, Service } from "@/lib/types";

export function splitList(value?: string) {
  return (value ?? "")
    .split(",")
    .map((part) => part.trim())
    .filter(Boolean);
}

/** Splits "vpn.example.com:51820", also with an IPv6 address in brackets. */
export function splitEndpoint(endpoint?: string, defaultPort = 51820) {
  const match = /^\[?(.*?)\]?:(\d+)$/.exec(endpoint ?? "");
  return match ? { host: match[1], port: match[2] } : { host: endpoint ?? "", port: String(defaultPort) };
}

const problemLabels = {
  revoked: "Tunnel revoked",
  missing: "Online, no tunnel",
  off: "Tunnel is off",
  failed: "Tunnel is not running"
};

export function nodeState(node: Node, now = Date.now()): { tone: Tone; label: string } {
  if (node.status === "online") {
    if (node.tunnel_status === "connected") {
      return { tone: "ok", label: "Online" };
    }
    if (node.tunnel_problem === "blocked") {
      return { tone: "warn", label: `UDP ${splitEndpoint(node.wg_endpoint).port} does not arrive` };
    }
    return { tone: "warn", label: problemLabels[node.tunnel_problem ?? "missing"] };
  }
  if (!hasDate(node.last_heartbeat_at)) {
    return { tone: "wait", label: "Never connected" };
  }
  const since = formatRelative(node.last_heartbeat_at, "", now);
  return { tone: "bad", label: since.endsWith(" ago") ? `Offline for ${since.slice(0, -4)}` : "Offline" };
}

/** What a person has to do so that an online node gets its tunnel. */
export function nodeRemedy(node: Node) {
  if (node.status !== "online" || node.tunnel_status === "connected") {
    return null;
  }
  const { host, port } = splitEndpoint(node.wg_endpoint);
  switch (node.tunnel_problem) {
    case "blocked":
      return `Open UDP port ${port} on ${host}, in the firewall and at the provider`;
    case "off":
    case "failed":
      return "Check the tunnel in the settings";
    default:
      return "Install the node again";
  }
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
  return splitList(node.advertised_subnets);
}

/** Networks that more than one node shares. Only the first node gets the traffic. */
export function sharedTwice(node: Node, networks: string[], nodes: Node[]) {
  return networks.flatMap((network) => {
    const others = nodes.filter((other) => other.id !== node.id && subnetsOf(other).includes(network));
    if (others.length === 0) return [];
    const first = [node, ...others].sort((a, b) => a.id - b.id)[0];
    return [{ network, others: others.map((other) => other.name), first: first.name }];
  });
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

const attemptReasons = {
  used: "the command was already used",
  expired: "the command has expired",
  insecure: "nodes need the HTTPS address of the dashboard",
  tunnel_off: "the tunnel is off"
};

/** Why the last machine that tried the command was turned away. */
export function rejectedAttempt(token?: NodeEnrollmentToken) {
  if (!token?.last_attempt_error || !hasDate(token.last_attempt_at)) {
    return null;
  }
  const time = new Intl.DateTimeFormat(LOCALE, { timeStyle: "short" }).format(new Date(token.last_attempt_at));
  return `${token.last_attempt_name || "A machine"} tried at ${time}, but ${attemptReasons[token.last_attempt_error]}`;
}

const TUNNEL_TAKES_MS = 20_000;

export function installState(token?: NodeEnrollmentToken, node?: Node, now = Date.now()): { tone: Tone; label: string } {
  if (!node) {
    const rejected = rejectedAttempt(token);
    return rejected ? { tone: "bad", label: rejected } : { tone: "wait", label: "Waiting for the node" };
  }
  const state = nodeState(node, now);
  if (state.tone === "ok") {
    return { tone: "ok", label: `${node.name} is connected` };
  }
  const since = new Date(token?.used_at ?? node.created_at).getTime();
  return now - since < TUNNEL_TAKES_MS
    ? { tone: "wait", label: `${node.name} is connecting` }
    : { tone: state.tone, label: `${node.name}: ${state.label}` };
}
