import { describe, expect, it } from "vitest";

import { findAppIcon } from "@/lib/app-icons";
import { appName, type Container, type ContainerList, iconHints, pagePort, portBehind, serviceStart, templateOf, unpublished, waitingForLabels } from "@/lib/containers";
import type { Domain } from "@/lib/types";

const port = (container_port: number, published = container_port) => ({ protocol: "tcp" as const, host: "127.0.0.1", port: published, container_port });
const container = (values: Partial<Container>): Container => ({
  name: "app",
  image: "example/app",
  ports: [port(80, 8080)],
  node_id: null,
  hidden: false,
  wants_service: false,
  service_id: null,
  problem: "",
  ...values
});

describe("templateOf", () => {
  it("knows apps by their image", () => {
    expect(templateOf("ghcr.io/immich-app/immich-server:v2")?.name).toBe("Immich");
    expect(templateOf("adguard/adguardhome")?.name).toBe("AdGuard Home");
    expect(templateOf("ghcr.io/home-assistant/home-assistant:stable")?.name).toBe("Home Assistant");
    expect(templateOf("localhost:5000/louislam/uptime-kuma:2@sha256:abc")?.name).toBe("Uptime Kuma");
    expect(templateOf("plexinc/pms-docker")?.name).toBe("Plex");
  });

  it("does not guess", () => {
    expect(templateOf("simplexchat/smp-server")).toBeUndefined();
    expect(templateOf("gitea.example.com/me/shop:nextcloud")).toBeUndefined();
  });
});

describe("found containers", () => {
  it("picks the port of the page", () => {
    expect(pagePort(container({ image: "portainer/portainer-ce", ports: [port(8000), port(9000), port(9443)] }))?.container_port).toBe(9000);
    expect(pagePort(container({ ports: [port(22), port(3000)] }))?.container_port).toBe(3000);
    expect(pagePort(container({ image: "postgres:18", ports: [port(5432)] }))).toBeUndefined();
    expect(pagePort(container({ image: "tecnativa/docker-socket-proxy", ports: [port(2375)] }))).toBeUndefined();
    expect(pagePort(container({ ports: null }))).toBeUndefined();
  });

  it("names them", () => {
    expect(appName(container({ name: "media-jellyfin-1", image: "jellyfin/jellyfin" }))).toBe("Jellyfin");
    expect(appName(container({ name: "my_shop_1" }))).toBe("My shop");
    expect(appName(container({ labels: { name: "Films" }, image: "jellyfin/jellyfin" }))).toBe("Films");
  });

  it("shows the logo of the app, not of its publisher", () => {
    expect(findAppIcon(...iconHints(container({ image: "traefik/whoami:v1" })))).toBeNull();
    expect(findAppIcon(...iconHints(container({ image: "vaultwarden/server" })))?.slug).toBe("vaultwarden");
    expect(findAppIcon(...iconHints(container({ image: "lscr.io/linuxserver/sonarr" })))?.slug).toBe("sonarr");
  });

  it("leaves out what is published, hidden, without a page or handled by labels", () => {
    const list: ContainerList = {
      servers: [
        { node_id: null, labels_allowed: true, error: "" },
        { node_id: 4, labels_allowed: false, error: "" }
      ],
      containers: [
        container({ name: "wiki" }),
        container({ name: "published", service_id: 3 }),
        container({ name: "secret", hidden: true }),
        container({ name: "db", ports: [port(5432)] }),
        container({ name: "label", wants_service: true }),
        container({ name: "waiting", wants_service: true, node_id: 4 })
      ],
      services: []
    };
    expect(unpublished(list).map((item) => item.name)).toEqual(["waiting", "wiki"]);
    expect(unpublished(list, true).map((item) => item.name)).toEqual(["secret"]);
    expect(waitingForLabels(list).map((entry) => [entry.server.node_id, entry.containers.length])).toEqual([[4, 1]]);
  });
});

describe("serviceStart", () => {
  const domains = [
    { id: 1, name: "example.com" },
    { id: 2, name: "home.example.com" }
  ] as Domain[];

  it("fills in the form", () => {
    const start = serviceStart(container({ image: "jellyfin/jellyfin", ports: [port(8096, 18096)], node_id: 7, labels: { host: "media.home.example.com" } }), domains);
    expect(start).toEqual({
      template: "Jellyfin",
      name: "Jellyfin",
      subdomain: "media",
      domainID: "2",
      scheme: "http",
      host: "127.0.0.1",
      port: "18096",
      nodeID: "7"
    });
    expect(serviceStart(container({ labels: { host: "a.badexample.com" } }), domains).domainID).toBeNull();
  });

  it("follows the container only while the target leads to it", () => {
    const item = container({ node_id: 7 });
    const target = { host: "127.0.0.1", port: "8080", scheme: "http", nodeID: "7" };
    expect(portBehind(item, target)?.container_port).toBe(80);
    expect(portBehind(item, { ...target, port: "81" })).toBeUndefined();
    expect(portBehind(item, { ...target, nodeID: null })).toBeUndefined();
  });
});
