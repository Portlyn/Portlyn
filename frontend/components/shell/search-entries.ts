import { areaHref, areas } from "@/components/settings/areas";
import { sections } from "@/lib/navigation";
import { formatPortRange } from "@/lib/port-forwards";
import { serviceHostname } from "@/lib/service-host";
import type { Domain, Group, MeshClient, Node, PortForward, Service, User } from "@/lib/types";

export interface Entry {
  id: string;
  label: string;
  sub?: string;
  href: string;
  /** What people may type instead of the name. */
  words?: string;
}

export interface EntryGroup {
  label: string;
  items: Entry[];
}

const otherWords: Record<string, string> = {
  "/overview": "lockdown emergency panic close everything",
  "/networks": "home office address ip dynamic dns allowlist",
  "/system": "backup restore version update database health",
  "/audit-webhooks": "notifications webhook discord slack ntfy outage",
  "/audit-logs": "history changes activity",
  "/access-log": "visitors blocked csv export",
  "/traffic": "statistics visitors bandwidth volume countries",
  "/device-certificates": "client certificate mtls p12 authority",
  "/access-tester": "why denied check",
  "/ports": "game server minecraft tcp udp forward friends join link",
  "/clients": "vpn wireguard phone laptop",
  "/certificates": "https tls ssl",
  "/exposure": "open public risk",
  "/api-tokens": "keys automation terraform",
  "/security": "password passkey 2fa authenticator sessions",
  "/settings?area=sso": "oidc sso google microsoft entra github authentik authelia keycloak pocket id zitadel kanidm login",
  "/settings?area=email": "smtp mail",
  "/settings?area=network": "geoip country crowdsec block",
  "/settings?area=requests": "privacy ip addresses retention bandwidth",
  "/settings?area=tunnel": "wireguard endpoint",
  "/settings?area=security": "mfa 2fa session password",
  "/settings?area=sign-in": "logo colours branding"
};

export function pageEntries(): EntryGroup {
  const pages = sections.flatMap((section) =>
    section.pages.map((page) => ({ label: page.label, sub: page.label === section.label ? undefined : section.label, href: page.href }))
  );
  const settings = areas.map((area) => ({ label: area.label, sub: "Settings", href: areaHref(area.value) }));
  const account = { label: "Account and security", sub: undefined, href: "/security" };
  return {
    label: "Pages",
    items: [...pages, ...settings, account].map((page) => ({ ...page, id: page.href, words: otherWords[page.href] }))
  };
}

export interface Known {
  services: Service[];
  ports: PortForward[];
  domains: Domain[];
  nodes: Node[];
  devices: MeshClient[];
  users: User[];
  groups: Group[];
}

export function knownEntries(known: Partial<Known>): EntryGroup[] {
  const group = <T extends { id: number }>(label: string, items: T[] | undefined, entry: (item: T) => Omit<Entry, "id">): EntryGroup => ({
    label,
    items: (items ?? []).map((item) => ({ id: `${label}-${item.id}`, ...entry(item) }))
  });
  return [
    group("Services", known.services, (item) => ({
      label: item.name,
      sub: serviceHostname(item),
      href: `/services/detail?id=${item.id}`,
      words: item.target_url
    })),
    group("Ports", known.ports, (item) => ({
      label: item.name,
      sub: `Port ${formatPortRange(item.listen_port, item.port_count)}`,
      href: "/ports",
      words: `${item.target_host}:${item.target_port}`
    })),
    group("Domains", known.domains, (item) => ({ label: item.name, href: "/domains" })),
    group("Nodes", known.nodes, (item) => ({ label: item.name, sub: item.wg_tunnel_ip, href: "/nodes" })),
    group("Devices", known.devices, (item) => ({ label: item.name, sub: item.wg_tunnel_ip, href: "/clients" })),
    group("Users", known.users, (item) => ({
      label: item.display_name || item.email,
      sub: item.display_name ? item.email : undefined,
      href: `/users/detail?id=${item.id}`,
      words: item.username
    })),
    group("Groups", known.groups, (item) => ({ label: item.name, href: `/groups/detail?id=${item.id}` }))
  ];
}

/** Every word has to appear somewhere. Matches at the start of the name come first. */
export function find(groups: EntryGroup[], query: string, limit = 6): EntryGroup[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const rank = (entry: Entry) => {
    const label = entry.label.toLowerCase();
    const all = `${label} ${entry.sub ?? ""} ${entry.words ?? ""}`.toLowerCase();
    if (!words.every((word) => all.includes(word))) return -1;
    if (label.startsWith(words[0] ?? "")) return 0;
    return words.every((word) => label.includes(word)) ? 1 : 2;
  };
  return groups
    .map((group) => ({
      label: group.label,
      items: group.items
        .map((entry) => ({ entry, rank: rank(entry) }))
        .filter((item) => item.rank >= 0)
        .sort((a, b) => a.rank - b.rank)
        .slice(0, limit)
        .map((item) => item.entry)
    }))
    .filter((group) => group.items.length > 0);
}
