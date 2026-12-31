import { describe, expect, it } from "vitest";

import { buildReturnTarget, routeLoginPath, serviceAddress } from "@/components/auth/route-target";
import type { RouteAuthService } from "@/lib/types";

const service = { id: 4, name: "Wiki", domain_name: "wiki.example.com", path: "/" } as RouteAuthService;

describe("return target of a service", () => {
  it("accepts addresses on the host of the service", () => {
    expect(buildReturnTarget(service, "http://wiki.example.com/page?a=1")?.toString()).toBe("http://wiki.example.com/page?a=1");
    expect(buildReturnTarget(service, "/page")?.toString()).toBe("http://wiki.example.com/page");
  });

  it("opens the service itself for a missing or foreign address", () => {
    for (const returnTo of [null, "https://evil.example/", "javascript:alert(1)", "https://user:pw@wiki.example.com/"]) {
      expect(buildReturnTarget(service, returnTo)?.toString()).toBe("http://wiki.example.com/");
    }
  });

  it("needs a full address for wildcard hosts", () => {
    const wildcard = { ...service, domain_name: "*.example.com" } as RouteAuthService;
    expect(buildReturnTarget(wildcard, null)).toBeNull();
    expect(buildReturnTarget(wildcard, "/page")).toBeNull();
    expect(buildReturnTarget(wildcard, "http://app.example.com/")?.hostname).toBe("app.example.com");
  });
});

describe("route login path", () => {
  it("carries the service and the return address", () => {
    expect(routeLoginPath(4, null)).toBe("/route-login?serviceId=4");
    expect(routeLoginPath("4", "https://wiki.example.com/a?b=1", true)).toBe(
      "/route-login?serviceId=4&continue=1&returnTo=https%3A%2F%2Fwiki.example.com%2Fa%3Fb%3D1"
    );
  });

  it("shows the path only when there is one", () => {
    expect(serviceAddress(service)).toBe("wiki.example.com");
    expect(serviceAddress({ ...service, path: "/docs" })).toBe("wiki.example.com/docs");
  });
});
