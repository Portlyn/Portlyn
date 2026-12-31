import { apiFetch, setApiToken } from "@/lib/api";
import type { OfferedProvider } from "@/lib/sign-in-providers";
import type { LoginResponse, User, UserRole } from "@/lib/types";

export interface Invitation {
  id: number;
  name: string;
  email: string;
  role: UserRole;
  group_ids: number[];
  service_ids: number[];
  expires_at: string;
  created_at: string;
}

/** What an invited person may know. */
export interface OpenInvitation extends Pick<Invitation, "name" | "email"> {
  /** Can be used instead of a password. */
  providers: OfferedProvider[];
}

/** The answer after creating or renewing, the only one with the link. */
export interface InvitationLink extends Invitation {
  link: string;
  mail: "off" | "sent" | "failed";
}

export interface UserService {
  id: number;
  name: string;
  hostname: string;
  path: string;
  target_url: string;
  enabled: boolean;
  through: "" | "public" | "account" | "pin" | "email_code" | "certificate" | "role" | "group" | "direct";
  groups: string[];
  service_group: string;
  direct: boolean;
  can_be_direct: boolean;
}

export interface AccessRequest {
  id: number;
  user_id: number;
  user_name: string;
  user_email: string;
  service_id: number;
  service_name: string;
  created_at: string;
}

export interface OwnAccessRequest {
  service_id: number;
  status: "open" | "refused" | "allowed";
}

/** Why somebody gets into a service, in a few words. */
export function throughText(service: UserService, role: UserRole) {
  const reason = {
    "": "No access",
    public: "Anyone",
    account: "Everyone with an account",
    pin: "With the PIN",
    email_code: "With a code by email",
    certificate: "With a device certificate",
    role: role === "admin" ? "As an admin" : "As a viewer",
    group: `Through ${service.groups.join(", ")}`,
    direct: "Directly"
  }[service.through];
  return [reason, service.service_group && `set in ${service.service_group}`, !service.enabled && "paused"].filter(Boolean).join(", ");
}

export function invitationName(invitation: Pick<Invitation, "name" | "email">) {
  return invitation.name || invitation.email;
}

interface InvitedPerson {
  token: string;
  email: string;
  display_name: string;
}

const open = { auth: false, handleUnauthorized: false };

function post<T>(path: string, body: unknown) {
  return apiFetch<T>(`/api/v1/auth/invitation/${path}`, { method: "POST", body: JSON.stringify(body) }, open);
}

export function openInvitation(token: string) {
  return post<OpenInvitation>("open", { token });
}

async function signedIn(answer: Promise<LoginResponse>): Promise<User> {
  const response = await answer;
  setApiToken(response.token || null);
  return response.user;
}

export function acceptWithPassword(person: InvitedPerson, password: string) {
  return signedIn(post<LoginResponse>("accept", { ...person, password }));
}

export function beginInvitationPasskey(person: InvitedPerson) {
  return post<{ options: unknown; session_id: string }>("passkey/begin", person);
}

export function acceptWithPasskey(person: InvitedPerson, sessionID: string, credential: unknown) {
  return signedIn(post<LoginResponse>("passkey/finish", { ...person, session_id: sessionID, credential }));
}
