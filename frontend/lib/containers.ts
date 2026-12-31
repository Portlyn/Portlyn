import { type ServiceTemplate, serviceTemplates } from "@/lib/service-templates";
import type { Domain } from "@/lib/types";

export interface ContainerPort {
  protocol: "tcp" | "udp";
  host: string;
  port: number;
  container_port: number;
}

export interface Container {
  name: string;
  image: string;
  labels?: Record<string, string>;
  ports: ContainerPort[] | null;
  /** Null stands for the hub itself, here and below. */
  node_id: number | null;
  hidden: boolean;
  wants_service: boolean;
  service_id: number | null;
  problem: string;
}

export interface ContainerServer {
  node_id: number | null;
  labels_allowed: boolean;
  error: string;
}

export interface ContainerService {
  service_id: number;
  node_id: number | null;
  container: string;
  by_label: boolean;
  fixed: Array<"name" | "access">;
  paused: boolean;
  problem: string;
}

export interface ContainerList {
  servers: ContainerServer[];
  containers: Container[];
  services: ContainerService[];
}

/** SSH, mail, DNS, the Docker API, databases, caches and message queues have no web page. */
const withoutPage = new Set([
  21, 22, 25, 53, 110, 143, 465, 587, 853, 993, 995, 1433, 1521, 1883, 2375, 2376, 3306, 4222, 5432, 5672, 6379, 6380, 8883, 9042, 9092, 11211, 27017
]);
const usualPorts = [80, 8080, 3000, 8000, 5000, 443, 8443];

const letters = (text: string) => text.toLowerCase().replace(/[^a-z0-9]/g, "");

/** Finds the known app of an image such as ghcr.io/immich-app/immich-server:v2. */
export function templateOf(image: string): ServiceTemplate | undefined {
  const parts = image.toLowerCase().split("@")[0].split("/");
  if (parts.length > 1 && /[.:]|^localhost$/.test(parts[0])) parts.shift();
  const words = parts.join("/").replace(/:[^/]*$/, "").split(/[^a-z0-9]+/);
  return serviceTemplates.find((template) => {
    const name = letters(template.name);
    return words.some((_, index) => words.slice(index).join("").startsWith(name));
  });
}

export function pagePorts(container: Container) {
  return (container.ports ?? []).filter((port) => port.protocol === "tcp" && !withoutPage.has(port.container_port));
}

export function pagePort(container: Container): ContainerPort | undefined {
  const ports = pagePorts(container);
  const usual = templateOf(container.image)?.port;
  return [usual, ...usualPorts].map((number) => ports.find((port) => port.container_port === number)).find(Boolean) ?? ports[0];
}

export function appName(container: Container) {
  const known = container.labels?.name || templateOf(container.image)?.name;
  if (known) return known;
  const plain = container.name
    .replace(/[-_]\d+$/, "")
    .replace(/[-_]+/g, " ")
    .trim();
  return plain.charAt(0).toUpperCase() + plain.slice(1);
}

/** The publisher of an image is no hint, traefik/whoami is not Traefik. */
export function iconHints(container: Container) {
  const app = container.image.split("@")[0].split("/").pop()?.split(":")[0];
  return [container.labels?.name, templateOf(container.image)?.name, app, container.name];
}

/** Containers with a page that no service leads to yet. */
export function unpublished(list: ContainerList, hidden = false) {
  const byLabel = new Set(list.servers.filter((server) => server.labels_allowed).map((server) => server.node_id));
  return list.containers
    .filter((item) => item.service_id === null && item.hidden === hidden && pagePort(item) && !(item.wants_service && byLabel.has(item.node_id)))
    .sort((a, b) => appName(a).localeCompare(appName(b)));
}

/** Servers whose containers wait for the permission to use labels. */
export function waitingForLabels(list: ContainerList) {
  return list.servers
    .filter((server) => !server.labels_allowed)
    .map((server) => ({
      server,
      containers: list.containers.filter((item) => item.node_id === server.node_id && item.wants_service && !item.hidden)
    }))
    .filter((entry) => entry.containers.length > 0);
}

export const containerKey = (container: Pick<Container, "node_id" | "name">) => `${container.node_id ?? 0}/${container.name}`;

/** What a new service for the container starts with. */
export function serviceStart(container: Container, domains: Domain[]) {
  const port = pagePort(container);
  const name = appName(container);
  // An exporter or a backup job has the name of the app in its image, but not its sign-in.
  const known = templateOf(container.image);
  const host = container.labels?.host?.toLowerCase() ?? "";
  const domain = domains
    .filter((item) => host === item.name || host.endsWith(`.${item.name}`))
    .sort((a, b) => b.name.length - a.name.length)[0];
  const encrypted = container.labels?.scheme === "https" || port?.container_port === 443 || port?.container_port === 8443;
  return {
    template: known && !(known.public && known.port !== port?.container_port) ? known.name : null,
    name,
    subdomain: domain ? host.slice(0, -domain.name.length).replace(/\.$/, "") : null,
    domainID: domain ? String(domain.id) : null,
    scheme: encrypted ? ("https" as const) : ("http" as const),
    host: port?.host ?? "",
    port: port ? String(port.port) : "",
    nodeID: container.node_id === null ? null : String(container.node_id)
  };
}

/** The port of the container a target leads to, so that the service can follow it. */
export function portBehind(container: Container, target: { host: string; port: string; scheme: string; nodeID: string | null }) {
  if ((container.node_id === null ? null : String(container.node_id)) !== target.nodeID) return undefined;
  const number = Number(target.port.trim() || (target.scheme === "https" ? 443 : 80));
  return (container.ports ?? []).find((port) => port.protocol === "tcp" && port.host === target.host.trim() && port.port === number);
}
