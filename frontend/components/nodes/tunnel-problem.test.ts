import { describe, expect, it } from "vitest";

import { tunnelProblem } from "@/components/nodes/tunnel-problem";
import { ApiError } from "@/lib/api";

describe("tunnelProblem", () => {
  it("names the setting and the reason", () => {
    expect(tunnelProblem(new ApiError("UDP port 51820 on this server is already in use", 409, "tunnel_port_in_use"))).toEqual({
      setting: "port",
      code: "tunnel_port_in_use",
      text: "UDP port 51820 on this server is already in use"
    });
    expect(tunnelProblem(new ApiError("x", 409, "tunnel_address_proxied"))?.text).toContain("Cloudflare proxy");
    expect(tunnelProblem(new ApiError("x", 403, "tunnel_revoked"))).toBeNull();
    expect(tunnelProblem(new Error("offline"))).toBeNull();
  });
});
