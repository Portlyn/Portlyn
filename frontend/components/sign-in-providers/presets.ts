import type { ProviderKind } from "@/lib/sign-in-providers";

interface Address {
  label: string;
  placeholder: string;
}

export interface Preset {
  label: string;
  /** Left out when the address is always the same. */
  address?: Address;
  /** The part of the address that names the realm or the app. */
  part?: Address;
  issuer: (address: string, part: string, clientId: string) => string;
  /** The page of the provider where the client is created. */
  page: (address: string, part: string) => string;
  /** The claim that has the groups when nobody changed anything. Empty when there is none. */
  claim: string;
  /** Always tells whether an address is confirmed, or never does. */
  verified?: boolean;
  /** Can stand in the own network. */
  own?: boolean;
}

const plain = (address: string) => address;

export const presets: Record<ProviderKind, Preset> = {
  google: {
    label: "Google",
    issuer: () => "https://accounts.google.com",
    page: () => "https://console.cloud.google.com/auth/clients",
    claim: "",
    verified: true
  },
  microsoft: {
    label: "Microsoft Entra ID",
    address: { label: "Directory ID", placeholder: "00000000-0000-0000-0000-000000000000" },
    issuer: (directory) => `https://login.microsoftonline.com/${directory}/v2.0`,
    page: () => "https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade",
    claim: "groups",
    verified: false
  },
  github: {
    label: "GitHub",
    issuer: () => "https://github.com",
    page: () => "https://github.com/settings/applications/new",
    claim: "groups",
    verified: true
  },
  authentik: {
    label: "Authentik",
    address: { label: "Address", placeholder: "https://auth.example.com" },
    part: { label: "Slug of the application", placeholder: "portlyn" },
    issuer: (address, slug) => `${address}/application/o/${slug}/`,
    page: (address) => `${address}/if/admin/#/core/applications`,
    claim: "groups",
    own: true
  },
  authelia: {
    label: "Authelia",
    address: { label: "Address", placeholder: "https://auth.example.com" },
    issuer: plain,
    page: () => "https://www.authelia.com/configuration/identity-providers/openid-connect/clients/",
    claim: "groups",
    own: true
  },
  keycloak: {
    label: "Keycloak",
    address: { label: "Address", placeholder: "https://auth.example.com" },
    part: { label: "Realm", placeholder: "home" },
    issuer: (address, realm) => `${address}/realms/${realm}`,
    page: (address, realm) => `${address}/admin/master/console/#/${realm}/clients`,
    claim: "realm_access.roles",
    own: true
  },
  pocketid: {
    label: "Pocket ID",
    address: { label: "Address", placeholder: "https://id.example.com" },
    issuer: plain,
    page: (address) => `${address}/settings/admin/oidc-clients`,
    claim: "groups",
    own: true
  },
  zitadel: {
    label: "Zitadel",
    address: { label: "Address", placeholder: "https://id.example.com" },
    issuer: plain,
    page: (address) => `${address}/ui/console/projects`,
    claim: "urn:zitadel:iam:org:project:roles",
    own: true
  },
  kanidm: {
    label: "Kanidm",
    address: { label: "Address", placeholder: "https://idm.example.com" },
    issuer: (address, _part, clientId) => `${address}/oauth2/openid/${clientId}`,
    page: () => "https://kanidm.github.io/kanidm/stable/integrations/oauth2.html",
    claim: "groups",
    own: true
  },
  other: {
    label: "Other",
    address: { label: "Address", placeholder: "https://id.example.com" },
    issuer: plain,
    page: () => "",
    claim: "groups",
    own: true
  }
};

/** Takes the fields of the form out of a stored address. Null when it has another shape. */
export function splitIssuer(kind: ProviderKind, issuer: string, clientId = ""): { address: string; part: string } | null {
  const { address, part } = presets[kind];
  if (!address) return { address: "", part: "" };
  const hole = "\u0001";
  const patterns = presets[kind].issuer(hole, part ? "\u0002" : "", clientId).replace(/\/$/, "");
  const [before, rest] = patterns.split(hole);
  const [middle, after = ""] = rest.split("\u0002");
  const value = issuer.trim().replace(/\/+$/, "");
  if (!value.startsWith(before) || !value.endsWith(after)) return null;
  const inner = value.slice(before.length, value.length - after.length);
  if (!part) {
    return inner.endsWith(middle) ? { address: inner.slice(0, inner.length - middle.length), part: "" } : null;
  }
  const at = inner.lastIndexOf(middle);
  const name = at < 0 ? "" : inner.slice(at + middle.length);
  return name && !name.includes("/") ? { address: inner.slice(0, at), part: name } : null;
}

/** Copied addresses often lead to the discovery document or end with a slash. */
export function cleanAddress(value: string) {
  return value
    .trim()
    .replace(/\/\.well-known\/openid-configuration$/, "")
    .replace(/\/+$/, "");
}
