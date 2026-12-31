export interface ServiceTemplate {
  name: string;
  port: number;
  scheme: "http" | "https" | "ssh" | "vnc";
  /** Apps that should only be open to admins at first. */
  adminOnly?: boolean;
  public?: boolean;
}

export const serviceTemplates: ServiceTemplate[] = [
  { name: "SSH", port: 22, scheme: "ssh", adminOnly: true },
  { name: "VNC", port: 5900, scheme: "vnc", adminOnly: true },
  { name: "AdGuard Home", port: 3000, scheme: "http", adminOnly: true },
  { name: "Excalidraw", port: 80, scheme: "http" },
  { name: "Gitea", port: 3000, scheme: "http" },
  { name: "Grafana", port: 3000, scheme: "http", adminOnly: true },
  { name: "Home Assistant", port: 8123, scheme: "http" },
  { name: "Immich", port: 2283, scheme: "http" },
  { name: "Jellyfin", port: 8096, scheme: "http" },
  { name: "n8n", port: 5678, scheme: "http", adminOnly: true },
  { name: "Nextcloud", port: 80, scheme: "http", public: true },
  { name: "PhotoPrism", port: 2342, scheme: "http" },
  { name: "Plex", port: 32400, scheme: "http", public: true },
  { name: "Portainer", port: 9000, scheme: "http", adminOnly: true },
  { name: "Uptime Kuma", port: 3001, scheme: "http" },
  { name: "Vaultwarden", port: 80, scheme: "http", public: true },
  { name: "Vikunja", port: 3456, scheme: "http" }
];
