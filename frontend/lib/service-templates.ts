export interface ServiceTemplate {
  name: string;
  port: number;
  scheme: "http" | "https";
  /** Apps that should only be open to admins at first. */
  adminOnly?: boolean;
  public?: boolean;
}

export const serviceTemplates: ServiceTemplate[] = [
  { name: "AdGuard Home", port: 3000, scheme: "http", adminOnly: true },
  { name: "Audiobookshelf", port: 80, scheme: "http" },
  { name: "Excalidraw", port: 80, scheme: "http" },
  { name: "Gitea", port: 3000, scheme: "http" },
  { name: "Grafana", port: 3000, scheme: "http", adminOnly: true },
  { name: "Home Assistant", port: 8123, scheme: "http" },
  { name: "Immich", port: 2283, scheme: "http" },
  { name: "Jellyfin", port: 8096, scheme: "http" },
  { name: "n8n", port: 5678, scheme: "http", adminOnly: true },
  { name: "Navidrome", port: 4533, scheme: "http" },
  { name: "Nextcloud", port: 80, scheme: "http", public: true },
  { name: "Paperless", port: 8000, scheme: "http" },
  { name: "PhotoPrism", port: 2342, scheme: "http" },
  { name: "Plex", port: 32400, scheme: "http", public: true },
  { name: "Portainer", port: 9000, scheme: "http", adminOnly: true },
  { name: "Seerr", port: 5055, scheme: "http" },
  { name: "Uptime Kuma", port: 3001, scheme: "http" },
  { name: "Vaultwarden", port: 80, scheme: "http", public: true },
  { name: "Vikunja", port: 3456, scheme: "http" }
];
