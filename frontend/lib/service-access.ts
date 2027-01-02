import type { AccessMethod, AccessMethodConfig, AccessMode, AccessPolicy, AuthPolicy, Service, ServiceGroup, UserRole } from "@/lib/types";

export type Who = "public" | "account" | "members" | "pin" | "email" | "certificate" | "inherit";

/** What services and service groups have in common. */
export interface AccessSource {
  mode: AccessMode;
  roles: UserRole[];
  groups: number[];
  users: number[];
  method: AccessMethod | undefined;
  config: AccessMethodConfig | undefined;
}

export interface AccessDraft {
  who: Who;
  /** Only sign-ins through the identity provider count. */
  sso: boolean;
  /** IDs of the accepted providers, none means all of them. */
  providers: string[];
  /** "role:admin", "group:3" or "user:5" */
  members: string[];
  pin: string;
  hint: string;
  /** Addresses, or a single domain. */
  emails: string[];
  /** A device certificate next to the sign-in. */
  certificate: "" | "required" | "accepted";
}

export function sourceOfService(service: Partial<Service>): AccessSource {
  return {
    mode: service.access_mode ?? "authenticated",
    roles: service.allowed_roles ?? [],
    groups: service.allowed_groups ?? [],
    users: service.allowed_users ?? [],
    method: service.access_method,
    config: service.access_method_config
  };
}

export function sourceOfGroup(group: Partial<ServiceGroup>): AccessSource {
  return {
    mode: group.default_access_policy?.access_mode ?? "authenticated",
    roles: group.default_access_policy?.allowed_roles ?? [],
    groups: group.default_access_policy?.allowed_groups ?? [],
    users: group.default_access_policy?.allowed_users ?? [],
    method: group.access_method,
    config: group.access_method_config
  };
}

export function whoOf(source: Pick<AccessSource, "mode" | "method"> & Partial<AccessSource>): Exclude<Who, "inherit"> {
  if (source.method === "client_cert") return "certificate";
  if (source.method === "pin") return "pin";
  if (source.method === "email_code") return "email";
  if (source.mode === "public" && source.method !== "oidc_only") return source.config?.client_cert === "required" ? "certificate" : "public";
  return source.mode === "restricted" ? "members" : "account";
}

export function draftOf(source: AccessSource, inherit = false): AccessDraft {
  const emails = source.config?.allowed_emails ?? [];
  const domain = source.config?.allowed_email_domain;
  return {
    who: inherit ? "inherit" : whoOf(source),
    sso: source.method === "oidc_only",
    providers: (source.config?.provider_ids ?? []).map(String),
    members: [
      ...source.roles.map((role) => `role:${role}`),
      ...source.groups.map((id) => `group:${id}`),
      ...source.users.map((id) => `user:${id}`)
    ],
    pin: "",
    hint: source.config?.hint ?? "",
    emails: emails.length > 0 ? emails : domain ? [domain] : [],
    certificate: source.config?.client_cert ?? ""
  };
}

function policyOf(draft: AccessDraft): AccessPolicy {
  const restricted = draft.who === "members" || (draft.who === "certificate" && draft.members.length > 0);
  return {
    access_mode: draft.who === "public" ? "public" : restricted ? "restricted" : "authenticated",
    allowed_roles: restricted
      ? draft.members.filter((entry) => entry.startsWith("role:")).map((entry) => entry.slice(5) as UserRole)
      : [],
    allowed_groups: restricted ? draft.members.filter((entry) => entry.startsWith("group:")).map((entry) => Number(entry.slice(6))) : [],
    allowed_service_groups: [],
    allowed_users: restricted ? peopleOf(draft) : []
  };
}

function peopleOf(draft: AccessDraft) {
  return draft.members.filter((entry) => entry.startsWith("user:")).map((entry) => Number(entry.slice(5)));
}

/** The own policy of a service that follows its group. Of it only the people count, on top of the group. */
export function policyBesideGroup(service: Service, draft?: AccessDraft): AccessPolicy {
  return {
    access_mode: service.access_mode,
    allowed_roles: service.allowed_roles ?? [],
    allowed_groups: service.allowed_groups ?? [],
    allowed_service_groups: [],
    allowed_users: draft ? peopleOf(draft) : []
  };
}

function methodOf(draft: AccessDraft): AccessMethod {
  if (draft.who === "pin") return "pin";
  if (draft.who === "email") return "email_code";
  if (draft.who === "certificate") return "client_cert";
  if (draft.who === "inherit") return "";
  return draft.sso && draft.who !== "public" ? "oidc_only" : "session";
}

function configOf(draft: AccessDraft): AccessMethodConfig {
  const hint = draft.hint.trim() ? { hint: draft.hint.trim() } : {};
  if (draft.who === "pin") {
    return { ...hint, ...(draft.pin.trim() ? { pin: draft.pin.trim() } : {}) };
  }
  if (draft.who === "email") {
    const [first] = draft.emails;
    if (first && !first.includes("@")) return { ...hint, allowed_email_domain: first };
    return { ...hint, ...(first ? { allowed_emails: draft.emails } : {}) };
  }
  if (methodOf(draft) === "oidc_only" && draft.providers.length > 0) {
    return { provider_ids: draft.providers.map(Number) };
  }
  return {};
}

export interface AccessPayload {
  policy: AccessPolicy;
  method: AccessMethod;
  config: AccessMethodConfig;
}

export function accessPayload(draft: AccessDraft): AccessPayload {
  const beside = draft.who !== "public" && draft.who !== "certificate" && draft.who !== "inherit";
  return { policy: policyOf(draft), method: methodOf(draft), config: { ...configOf(draft), client_cert: beside ? draft.certificate : "" } };
}

/** Older clients of the API still read this field. */
export function authPolicyOf(policy: AccessPolicy): AuthPolicy {
  if (policy.access_mode === "public") return "public";
  const adminsOnly = policy.access_mode === "restricted" && policy.allowed_groups.length === 0 && !policy.allowed_users?.length && policy.allowed_roles.join() === "admin";
  return adminsOnly ? "admin_only" : "authenticated";
}

export function accessProblem(draft: AccessDraft, pinExists: boolean): Partial<Record<"members" | "pin" | "emails", string>> {
  if (draft.who === "members" && draft.members.length === 0) return { members: "Choose at least one" };
  if (draft.who === "pin") {
    const length = draft.pin.trim().length;
    if (length === 0 && !pinExists) return { pin: "Set a PIN" };
    if (length > 0 && length < 4) return { pin: "At least 4 characters" };
  }
  if (draft.who === "email" && draft.emails.some((entry) => !entry.includes("@")) && draft.emails.length > 1) {
    return { emails: "Either addresses or one domain" };
  }
  return {};
}

export function memberNames(source: Pick<AccessSource, "roles" | "groups" | "users">, groupNames: Map<number, string>, people?: Map<number, string>) {
  const count = source.users.length;
  return [
    ...source.roles.map((role) => (role === "admin" ? "Admins" : "Viewers")),
    ...source.groups.map((id) => groupNames.get(id) ?? `Group ${id}`),
    ...(people ? source.users.map((id) => people.get(id) ?? `Person ${id}`) : count > 0 ? [count === 1 ? "1 person" : `${count} people`] : [])
  ];
}

/** Without the names of the people it only tells how many there are. */
export function whoText(source: AccessSource, groupNames: Map<number, string>, people?: Map<number, string>) {
  const who = signInText(source, groupNames, people);
  if (whoOf(source) === "certificate" || whoOf(source) === "public" || !source.config?.client_cert) return who;
  return source.config.client_cert === "required" ? `${who} and certificate` : `${who} or certificate`;
}

function signInText(source: AccessSource, groupNames: Map<number, string>, people?: Map<number, string>) {
  switch (whoOf(source)) {
    case "public":
      return "Public";
    case "pin":
      return "PIN";
    case "email":
      return "Email code";
    case "certificate":
      return "Device certificate";
    case "members":
      return memberNames(source, groupNames, people).join(", ") || "Nobody";
    default:
      return "Signed in";
  }
}

/** The service group that a service takes its access and more rules from. */
export function inheritedGroup(service: Service) {
  const groups = [...(service.service_groups ?? [])].sort((a, b) => a.id - b.id);
  return service.use_group_policy ? groups.find((item) => item.default_access_policy?.access_mode) : undefined;
}

/** The access that counts, no matter whether it is set here or in a service group. */
export function effectiveSource(service: Service): AccessSource {
  const group = inheritedGroup(service);
  const own = sourceOfService(service);
  const base = group ? sourceOfGroup(group) : own;
  return {
    ...base,
    users: group ? [...new Set([...base.users, ...own.users])] : own.users,
    mode: service.effective_access_mode ?? base.mode,
    method: service.effective_access_method ?? (service.access_method || base.method),
    config: service.effective_access_method_config ?? base.config
  };
}
