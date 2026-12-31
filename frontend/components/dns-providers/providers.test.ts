import { describe, expect, it } from "vitest";

import { credentialErrors, credentials } from "@/components/dns-providers/providers";

describe("credentials", () => {
  it("asks for the token of a provider", () => {
    expect(credentialErrors("cloudflare", { api_token: " " })).toHaveProperty("api_token");
    expect(credentialErrors("cloudflare", { api_token: "abc" })).toEqual({});
    expect(credentialErrors("hetzner", { api_token: "abc" })).toHaveProperty("dns_api_token");
  });

  it("wants both or none of the AWS keys", () => {
    expect(credentialErrors("route53", {})).toEqual({});
    expect(credentialErrors("route53", { access_key_id: "a" })).toHaveProperty("secret_access_key");
    expect(credentialErrors("route53", { secret_access_key: "b" })).toHaveProperty("access_key_id");
  });

  it("drops empty values and those of other providers", () => {
    expect(credentials("route53", { access_key_id: " a ", region: "", api_token: "x" })).toEqual({ access_key_id: "a" });
  });
});
