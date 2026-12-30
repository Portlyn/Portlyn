import type { PortForward, PortForwardPayload, PortProtocol } from "@/lib/types";

export const MAX_PORTS = 100;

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

export interface PortPreset {
  label: string;
  protocol: PortProtocol;
  ports: string;
}

export const portPresets: PortPreset[] = [
  { label: "Minecraft Java", protocol: "tcp", ports: "25565" },
  { label: "Minecraft Bedrock", protocol: "udp", ports: "19132" },
  { label: "Valheim", protocol: "udp", ports: "2456-2457" },
  { label: "Factorio", protocol: "udp", ports: "34197" },
  { label: "Palworld", protocol: "udp", ports: "8211" },
  { label: "Terraria", protocol: "tcp", ports: "7777" },
  { label: "Counter-Strike 2", protocol: "udp", ports: "27015" }
];

export interface PortForwardDraft {
  name: string;
  protocol: PortProtocol;
  ports: string;
  targetHost: string;
  targetPort: string;
  nodeID: string | null;
  proxyProtocol: boolean;
  ipAllowlist: string[];
  ipBlocklist: string[];
  allowedCountries: string[];
  blockedCountries: string[];
}

export function draftFrom(item?: PortForward | null): PortForwardDraft {
  return {
    name: item?.name ?? "",
    protocol: item?.protocol ?? "tcp",
    ports: item ? formatPortRange(item.listen_port, item.port_count) : "",
    targetHost: item?.target_host ?? "",
    targetPort: item && item.target_port !== item.listen_port ? String(item.target_port) : "",
    nodeID: item?.node_id ? String(item.node_id) : null,
    proxyProtocol: item?.proxy_protocol ?? false,
    ipAllowlist: item?.ip_allowlist ?? [],
    ipBlocklist: item?.ip_blocklist ?? [],
    allowedCountries: item?.allowed_countries ?? [],
    blockedCountries: item?.blocked_countries ?? []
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
    proxy_protocol: draft.protocol !== "udp" && draft.proxyProtocol,
    ip_allowlist: draft.ipAllowlist,
    ip_blocklist: draft.ipBlocklist,
    allowed_countries: draft.allowedCountries,
    blocked_countries: draft.blockedCountries
  };
}
