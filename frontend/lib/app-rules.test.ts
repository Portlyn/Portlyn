import { expect, it } from "vitest";

import { appWithRules, letsAppIn, rulesForApp } from "./app-rules";
import { parsePath } from "./access-rules";
import { serviceTemplates } from "./service-templates";

it("recognizes apps by the names people give their services", () => {
  expect(appWithRules("Paperless-ngx", "docs.example.com")).toBe("Paperless");
  expect(appWithRules("Cinema", "jellyfin.example.com")).toBe("Jellyfin");
  expect(appWithRules("Overseerr")).toBe("Seerr");
  expect(appWithRules("home-assistant")).toBe("Home Assistant");
  expect(appWithRules("Wiki", "wiki.example.com")).toBeNull();
  expect(appWithRules("Wiki", "wiki.plexhome.example")).toBeNull();
  expect(appWithRules("Overseerr", "plex-requests.example.com")).toBe("Seerr");
});

it("asks admins to sign in before it opens the rest", () => {
  const [admin, open] = rulesForApp("Immich");
  expect(admin).toMatchObject({ action: "authenticate" });
  expect(admin.paths).toContain("/api/admin");
  expect(open).toMatchObject({ action: "allow", paths: ["/.well-known/immich", "/api"] });
});

it("asks admins to sign in for changes on paths the app reads", () => {
  const rules = rulesForApp("Paperless", "/docs");
  expect(rules.map((rule) => rule.action)).toEqual(["authenticate", "authenticate", "allow"]);
  expect(rules[1]).toMatchObject({ methods: ["POST", "PUT", "PATCH", "DELETE"], paths: ["/docs/api/groups", "/docs/api/users"] });
  expect(rules[2].paths).toContain("/docs/api/users");
});

it("follows a service below a path", () => {
  const [, open] = rulesForApp("Navidrome", "/music/");
  expect(open.paths).toEqual(["/music/rest"]);
  expect(letsAppIn([open], "Navidrome", "/music")).toBe(true);
  expect(letsAppIn([open], "Navidrome")).toBe(false);
});

it("does not take a rule for the network at home for one that lets the app in", () => {
  const home = { name: "Home", action: "allow", sources: ["192.168.0.0/16"], paths: [] } as const;
  expect(letsAppIn([{ ...home, sources: [...home.sources], paths: [] }], "Immich")).toBe(false);
  expect(letsAppIn([{ ...home, sources: [], paths: [] }], "Immich")).toBe(true);
  expect(letsAppIn([{ ...home, sources: [], paths: [], methods: ["GET"] }], "Immich")).toBe(false);
});

it("only offers what the rule editor accepts and a template exists for", () => {
  for (const { name } of serviceTemplates) {
    const app = appWithRules(name);
    for (const rule of app ? rulesForApp(app) : []) {
      expect(rule.paths.length).toBeGreaterThan(0);
      for (const path of rule.paths) expect(parsePath(path)).toEqual({ value: path });
    }
  }
  for (const app of ["Audiobookshelf", "Home Assistant", "Immich", "Jellyfin", "Navidrome", "Nextcloud", "Paperless", "Plex", "Seerr", "Vaultwarden"]) {
    expect(serviceTemplates.map((item) => item.name)).toContain(app);
  }
});
