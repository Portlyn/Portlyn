import type { DNSProviderKind } from "@/lib/types";

export function credentialErrors(kind: DNSProviderKind, config: Record<string, string>) {
  const errors: Record<string, string> = {};
  const has = (key: string) => Boolean(config[key]?.trim());
  for (const field of kind.fields) {
    if (field.required && !has(field.key)) {
      errors[field.key] = field.options ? `Choose the ${field.label.toLowerCase()}` : `Enter the ${field.label}`;
    }
  }
  if (kind.type === "route53" && has("access_key_id") !== has("secret_access_key")) {
    errors[has("access_key_id") ? "secret_access_key" : "access_key_id"] = "The two keys belong together";
  }
  return errors;
}

/** Only what was filled in for this provider. */
export function credentials(kind: DNSProviderKind, config: Record<string, string>) {
  return Object.fromEntries(kind.fields.map(({ key }) => [key, config[key]?.trim() ?? ""] as const).filter(([, value]) => value));
}

/** A name that is still free, "Cloudflare" and then "Cloudflare 2". */
export function freeName(label: string, taken: string[]) {
  const used = new Set(taken.map((name) => name.toLowerCase()));
  if (!used.has(label.toLowerCase())) return label;
  let count = 2;
  while (used.has(`${label} ${count}`.toLowerCase())) count += 1;
  return `${label} ${count}`;
}
