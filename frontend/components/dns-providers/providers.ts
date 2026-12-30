import type { DNSProviderType } from "@/lib/types";

interface Credential {
  key: string;
  label: string;
  required?: boolean;
  secret?: boolean;
  hint?: string;
}

export const providerTypes: Record<DNSProviderType, { label: string; fields: Credential[] }> = {
  cloudflare: {
    label: "Cloudflare",
    fields: [
      { key: "api_token", label: "API token", required: true, secret: true, hint: "Needs the permission to edit DNS, the global API key does not work" }
    ]
  },
  hetzner: { label: "Hetzner", fields: [{ key: "dns_api_token", label: "DNS API token", required: true, secret: true }] },
  route53: {
    label: "AWS Route 53",
    fields: [
      { key: "access_key_id", label: "Access key ID", hint: "Leave empty to use the AWS credentials of the server" },
      { key: "secret_access_key", label: "Secret access key", secret: true },
      { key: "session_token", label: "Session token (optional)", secret: true },
      { key: "region", label: "Region (optional)" },
      { key: "hosted_zone_id", label: "Hosted zone ID (optional)" },
      { key: "profile", label: "Profile (optional)" }
    ]
  },
  digitalocean: { label: "DigitalOcean", fields: [{ key: "api_token", label: "API token", required: true, secret: true }] }
};

export function credentialErrors(type: DNSProviderType, config: Record<string, string>) {
  const errors: Record<string, string> = {};
  const has = (key: string) => Boolean(config[key]?.trim());
  for (const field of providerTypes[type].fields) {
    if (field.required && !has(field.key)) {
      errors[field.key] = `Enter the ${field.label}`;
    }
  }
  if (type === "route53" && has("access_key_id") !== has("secret_access_key")) {
    errors[has("access_key_id") ? "secret_access_key" : "access_key_id"] = "The two keys belong together";
  }
  return errors;
}

/** Only what was filled in for this type. */
export function credentials(type: DNSProviderType, config: Record<string, string>) {
  return Object.fromEntries(
    providerTypes[type].fields.map(({ key }) => [key, config[key]?.trim() ?? ""] as const).filter(([, value]) => value)
  );
}
