import { type Game, sidePorts } from "@/lib/games";
import { limitFields, type Limits, limitsOf } from "@/lib/limits";
import { type StartPageDraft, startPageFields, startPageOf } from "@/lib/start-page";
import type { PortForward, PortForwardPayload, PortProtocol } from "@/lib/types";

export const MAX_PORTS = 100;
export const MINECRAFT = "minecraft-java";

export interface PortRange {
  start: number;
  count: number;
}

export function parsePortRange(raw: string): PortRange | null {
  const match = /^(\d{1,5})(?:\s*-\s*(\d{1,5}))?$/.exec(raw.trim());
  if (!match) {
    return null;
  }
  const start = Number(match[1]);
  const end = match[2] === undefined ? start : Number(match[2]);
  const count = end - start + 1;
  if (start < 1 || end > 65535 || count < 1 || count > MAX_PORTS) {
    return null;
  }
  return { start, count };
}

export function formatPortRange(start: number, count: number) {
  return count > 1 ? `${start}-${start + count - 1}` : String(start);
}

export function protocolLabel(protocol: PortProtocol) {
  return protocol === "tcp+udp" ? "TCP + UDP" : protocol.toUpperCase();
}

export function formatBytes(bytes: number) {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1000 && unit < units.length - 1) {
    value /= 1000;
    unit += 1;
  }
  return `${value.toFixed(unit === 0 || value >= 100 ? 0 : 1)} ${units[unit]}`;
}

export interface PortForwardDraft {
  name: string;
  protocol: PortProtocol;
  ports: string;
  targetHost: string;
  targetPort: string;
  nodeID: string | null;
  /** Version of the PROXY protocol header, null to send none. */
  proxyProtocol: "1" | "2" | null;
  game: string | null;
  hostname: string;
  /** Missing while the port is open to others, a link may close it before the form is saved. */
  joinRequired?: boolean;
  startPage: StartPageDraft;
  limits: Limits;
  staysOpen: boolean;
}

export function draftFrom(item?: PortForward | null): PortForwardDraft {
  return {
    name: item?.name ?? "",
    protocol: item?.protocol ?? "tcp",
    ports: item ? formatPortRange(item.listen_port, item.port_count) : "",
    targetHost: item?.target_host ?? "",
    targetPort: item && item.target_port !== item.listen_port ? String(item.target_port) : "",
    nodeID: item?.node_id ? String(item.node_id) : null,
    proxyProtocol: item?.proxy_protocol ? (item.proxy_protocol_version === 1 ? "1" : "2") : null,
    game: item?.game || null,
    hostname: item?.hostname ?? "",
    joinRequired: item?.join_required || undefined,
    startPage: startPageOf(item),
    limits: limitsOf(item),
    staysOpen: item?.stays_open ?? false
  };
}

export function payloadFrom(draft: PortForwardDraft, isEdit: boolean): PortForwardPayload | null {
  const range = parsePortRange(draft.ports);
  const target = draft.targetPort.trim() ? parsePortRange(draft.targetPort) : range;
  if (!range || !target || (draft.targetPort.trim() && target.count !== 1)) {
    return null;
  }
  return {
    name: draft.name.trim(),
    protocol: draft.protocol,
    listen_port: range.start,
    port_count: range.count,
    target_host: draft.targetHost.trim(),
    target_port: target.start,
    ...(draft.nodeID ? { node_id: Number(draft.nodeID) } : isEdit ? { clear_node_id: true } : {}),
    proxy_protocol: draft.protocol !== "udp" && draft.proxyProtocol !== null,
    ...(draft.proxyProtocol ? { proxy_protocol_version: Number(draft.proxyProtocol) } : {}),
    game: draft.game ?? "",
    hostname: draft.game === MINECRAFT ? draft.hostname.trim() : "",
    join_required: draft.joinRequired,
    ...startPageFields(draft.startPage),
    ...limitFields(draft.limits),
    stays_open: draft.staysOpen
  };
}

/** A new game server may need more than one forward. The one players type comes first. */
export function payloadsFrom(draft: PortForwardDraft, games: Game[], isEdit: boolean): PortForwardPayload[] | null {
  const main = payloadFrom(draft, isEdit);
  if (!main) {
    return null;
  }
  const game = isEdit ? undefined : games.find((entry) => entry.id === draft.game);
  const others = game ? sidePorts(game) : [];
  return [
    main,
    ...others.map((ports) => ({
      ...main,
      name: `${main.name} ${formatPortRange(ports.first, ports.count)}`,
      protocol: ports.protocol,
      listen_port: ports.first,
      port_count: ports.count,
      target_port: ports.first,
      proxy_protocol: ports.protocol !== "udp" && main.proxy_protocol,
      ...startPageFields(startPageOf())
    }))
  ];
}
