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
});

it("asks admins to sign in before it opens the rest", () => {
  const [admin, open] = rulesForApp("Immich");
  expect(admin).toMatchObject({ action: "authenticate" });
  expect(admin.paths).toContain("/api/admin");
  expect(open).toMatchObject({ action: "allow", paths: ["/.well-known/immich", "/api"] });
});

it("follows a service below a path", () => {
  const [, open] = rulesForApp("Navidrome", "/music/");
  expect(open.paths).toEqual(["/music/rest"]);
  expect(letsAppIn([open], "Navidrome", "/music")).toBe(true);
  expect(letsAppIn([open], "Navidrome")).toBe(false);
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
