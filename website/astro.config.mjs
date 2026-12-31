import { defineConfig } from "astro/config";
import starlight from "@astrojs/starlight";
import starlightOpenAPI, { openAPISidebarGroups } from "starlight-openapi";

const section = (label, items) => ({ label, items });

export default defineConfig({
  site: "https://docs.portlyn.dev",
  integrations: [
    starlight({
      title: "Portlyn",
      description: "Self-hosted reverse proxy and access gateway.",
      social: [{ icon: "github", label: "GitHub", href: "https://github.com/portlyn/Portlyn" }],
      editLink: {
        baseUrl: "https://github.com/portlyn/Portlyn/edit/main/website/",
      },
      plugins: [
        starlightOpenAPI([
          { base: "api", label: "API reference", schema: "../openapi.yaml" },
        ]),
      ],
      sidebar: [
        section("Start here", ["start/quickstart", "start/install", "guides/expose-a-service", "guides/topologies", "guides/from-pangolin"]),
        section("Services", ["guides/service-settings", "guides/targets", "guides/docker", "guides/ssh-and-vnc", "guides/game-servers"]),
        section("Who gets in", [
          "guides/people",
          "guides/share-a-service",
          "guides/single-sign-on",
          "guides/apps-and-keys",
          "guides/device-certificates",
          "guides/networks-and-rules",
          "guides/countries",
        ]),
        section("Domains and devices", ["guides/tls", "guides/dns-providers", "guides/devices"]),
        section("Running it", [
          "guides/requests-and-traffic",
          "guides/alerts",
          "operations/update",
          "operations/backup-restore",
          "operations/break-glass",
          "operations/production-hardening",
          "operations/secret-rotation",
          "operations/ha-deployment",
        ]),
        section("Automate it", ["guides/setup-as-a-file", "guides/api", "guides/api-tokens"]),
        section("Reference", ["reference/cli", "reference/configuration"]),
        ...openAPISidebarGroups,
      ],
    }),
  ],
});
