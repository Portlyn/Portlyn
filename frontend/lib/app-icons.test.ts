import { describe, expect, it } from "vitest";

import { findAppIcon } from "@/lib/app-icons";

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
