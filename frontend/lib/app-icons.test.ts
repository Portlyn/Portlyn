import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

import { findAppIcon } from "@/lib/app-icons";
import { findAppSymbol } from "@/lib/app-symbols";

const games = JSON.parse(readFileSync(join(process.cwd(), "../internal/games/games.json"), "utf8")) as Array<{ id: string }>;

describe("findAppIcon", () => {
  it("matches names, aliases, images and hostnames", () => {
    expect(findAppIcon("Home Assistant")?.slug).toBe("homeassistant");
    expect(findAppIcon("Paperless")?.slug).toBe("paperlessngx");
    expect(findAppIcon("Media", "ghcr.io/immich-app/immich-server:v2")?.slug).toBe("immich");
    expect(findAppIcon("Status", "kuma.example.com")?.slug).toBe("uptimekuma");
  });

  it("prefers the first hint", () => {
    expect(findAppIcon("Gitea", "grafana.example.com")?.slug).toBe("gitea");
  });

  it("does not guess", () => {
    expect(findAppIcon("Wedding photos", "hochzeit.example.com")).toBeNull();
    expect(findAppIcon("", undefined)).toBeNull();
  });
});

describe("findAppSymbol", () => {
  it("has something for every game", () => {
    expect(games.filter(({ id }) => !findAppIcon(id) && !findAppSymbol(id)).map(({ id }) => id)).toEqual([]);
  });

  it("knows apps without a free logo", () => {
    for (const name of ["Navidrome", "Seerr", "Jellyseerr", "Lidarr", "ghcr.io/navidrome/navidrome:latest"]) {
      expect(findAppIcon(name) ?? findAppSymbol(name), name).not.toBeNull();
    }
    expect(findAppIcon("Audiobookshelf")?.slug).toBe("audiobookshelf");
  });

  it("does not take short names for a part of others", () => {
    expect(findAppSymbol("Trustee")).toBeNull();
    expect(findAppSymbol("Rust server")).not.toBeNull();
    expect(findAppIcon("RustDesk")?.slug).toBe("rustdesk");
  });
});
