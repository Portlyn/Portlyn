import { cleanAddress, presets, splitIssuer } from "@/components/sign-in-providers/presets";
import type { GroupMapping, Newcomers, ProviderKind, SignInProvider, SignInProviderPayload } from "@/lib/sign-in-providers";

export interface ProviderDraft {
  kind: ProviderKind;
  name: string;
  address: string;
  part: string;
  clientId: string;
  clientSecret: string;
  own: boolean;
  newcomers: Newcomers;
  domains: string[];
  approve: boolean;
  linkByEmail: boolean;
  verified: boolean;
  claim: string;
  admins: string[];
  groups: Array<{ groupId: string | null; values: string[] }>;
}

export function newDraft(kind: ProviderKind): ProviderDraft {
  return {
    kind,
    name: kind === "other" ? "" : presets[kind].label,
    address: "",
    part: "",
    clientId: "",
    clientSecret: "",
    own: false,
    newcomers: "nobody",
    domains: [],
    approve: false,
    // Own servers may let people register with any address.
    linkByEmail: presets[kind].verified === true,
    verified: presets[kind].verified ?? true,
    claim: presets[kind].claim,
    admins: [],
    groups: []
  };
}

export function draftFrom(item: SignInProvider): ProviderDraft {
  const fields = splitIssuer(item.kind, item.issuer_url, item.client_id);
  return {
    // An address that does not fit its preset is shown as it is.
    kind: fields ? item.kind : "other",
    name: item.name,
    address: fields?.address ?? item.issuer_url,
    part: fields?.part ?? "",
    clientId: item.client_id,
    clientSecret: "",
    own: item.allow_private_address,
    newcomers: item.newcomers,
    domains: item.email_domains,
    approve: item.approve_newcomers,
    linkByEmail: item.link_by_email,
    verified: item.require_verified_email,
    claim: item.groups_claim || presets[item.kind].claim,
    admins: item.admin_values,
    groups: item.group_mappings.map((mapping) => ({ groupId: String(mapping.group_id), values: mapping.values }))
  };
}

/** What the fields change to when another provider is chosen. Everything about people stays. */
export function switchKind(draft: ProviderDraft, kind: ProviderKind): ProviderDraft {
  const fresh = newDraft(kind);
  const ownName = draft.name.trim() !== "" && draft.name !== newDraft(draft.kind).name;
  return { ...draft, kind, name: ownName ? draft.name : fresh.name, address: "", part: "", verified: fresh.verified, claim: fresh.claim, linkByEmail: fresh.linkByEmail };
}

export function payloadOf(draft: ProviderDraft, enabled: boolean): SignInProviderPayload {
  const preset = presets[draft.kind];
  const mappings: GroupMapping[] = draft.groups.flatMap(({ groupId, values }) =>
    groupId && values.length > 0 ? [{ group_id: Number(groupId), values }] : []
  );
  const mapped = draft.admins.length > 0 || mappings.length > 0;
  const clientId = draft.clientId.trim();
  return {
    name: draft.name.trim(),
    kind: draft.kind,
    enabled,
    issuer_url: preset.issuer(cleanAddress(draft.address), draft.part.trim(), clientId),
    client_id: clientId,
    ...(draft.clientSecret ? { client_secret: draft.clientSecret.trim() } : {}),
    allow_private_address: Boolean(preset.own) && draft.own,
    newcomers: draft.newcomers,
    email_domains: draft.newcomers === "domains" ? draft.domains : [],
    approve_newcomers: draft.newcomers !== "nobody" && draft.approve,
    link_by_email: draft.linkByEmail,
    require_verified_email: draft.verified,
    // GitHub asks people for access to their organisations as soon as a claim is set.
    groups_claim: draft.kind === "github" && !mapped ? "" : draft.claim.trim(),
    admin_values: draft.admins,
    group_mappings: mappings
  };
}

/** A stored provider, only turned on or off. */
export function switched(item: SignInProvider, enabled: boolean): SignInProviderPayload {
  const { id: _id, redirect_url: _redirect, client_secret_configured: _secret, seen_values: _seen, last_tested_at: _at, last_test_result: _result, ...rest } = item;
  const { created_at: _created, updated_at: _updated, ...payload } = rest;
  return { ...payload, enabled };
}

export type DraftProblems = Partial<Record<"name" | "address" | "part" | "clientId" | "clientSecret" | "domains" | "claim" | "groups", string>>;

export function draftProblems(draft: ProviderDraft, item: SignInProvider | null, taken: string[]): DraftProblems {
  const preset = presets[draft.kind];
  const problems: DraftProblems = {};
  const name = draft.name.trim();
  if (!name) problems.name = "Enter a name";
  else if (taken.some((other) => other.toLowerCase() === name.toLowerCase())) problems.name = "This name is already used";
  if (preset.address && !draft.address.trim()) problems.address = "This is needed";
  if (preset.part && !draft.part.trim()) problems.part = "This is needed";
  if (!draft.clientId.trim()) problems.clientId = "This is needed";
  const moved = item !== null && (draft.kind !== item.kind || cleanAddress(payloadOf(draft, true).issuer_url) !== cleanAddress(item.issuer_url));
  if (!draft.clientSecret.trim() && (!item?.client_secret_configured || moved)) {
    problems.clientSecret = moved ? "Enter it again for the new address" : "This is needed";
  }
  if (draft.newcomers === "domains" && draft.domains.length === 0) problems.domains = "Enter at least one domain";
  if (draft.groups.some((row) => (row.groupId === null) !== (row.values.length === 0))) problems.groups = "Every line needs a group and a value";
  if (!draft.claim.trim() && (draft.admins.length > 0 || draft.groups.some((row) => row.values.length > 0))) problems.claim = "This is needed";
  return problems;
}
