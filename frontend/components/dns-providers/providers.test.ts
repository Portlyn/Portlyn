import { describe, expect, it } from "vitest";

import { credentialErrors, credentials, freeName } from "@/components/dns-providers/providers";
import type { DNSProviderKind } from "@/lib/types";

const kind = (type: string, fields: Array<Partial<DNSProviderKind["fields"][number]>>) => ({ type, label: type, creates_records: true, fields }) as DNSProviderKind;

const ovh = kind("ovh", [
  { key: "endpoint", label: "Region", required: true, options: [{ value: "ovh-eu", label: "Europe" }] },
  { key: "application_key", label: "Application key", required: true }
]);
const route53 = kind("route53", [{ key: "access_key_id", label: "Access key ID" }, { key: "secret_access_key", label: "Secret access key" }, { key: "region", label: "Region" }]);

describe("credentials", () => {
  it("asks for what the provider needs", () => {
    expect(credentialErrors(ovh, { application_key: " " })).toEqual({ endpoint: "Choose the region", application_key: "Enter the Application key" });
    expect(credentialErrors(ovh, { endpoint: "ovh-eu", application_key: "abc" })).toEqual({});
  });

  it("wants both or none of the AWS keys", () => {
    expect(credentialErrors(route53, {})).toEqual({});
    expect(credentialErrors(route53, { access_key_id: "a" })).toHaveProperty("secret_access_key");
    expect(credentialErrors(route53, { secret_access_key: "b" })).toHaveProperty("access_key_id");
  });

  it("drops empty values and those of other providers", () => {
    expect(credentials(route53, { access_key_id: " a ", region: "", api_token: "x" })).toEqual({ access_key_id: "a" });
  });

  it("finds a free name", () => {
    expect(freeName("Cloudflare", [])).toBe("Cloudflare");
    expect(freeName("Cloudflare", ["cloudflare", "Cloudflare 2"])).toBe("Cloudflare 3");
  });
});
