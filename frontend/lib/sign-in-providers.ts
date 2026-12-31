import type { LoginResponse, UserRole } from "@/lib/types";

export type ProviderKind =
  | "google"
  | "microsoft"
  | "github"
  | "authentik"
  | "authelia"
  | "keycloak"
  | "pocketid"
  | "zitadel"
  | "kanidm"
  | "other";

export interface OfferedProvider {
  id: number;
  name: string;
  kind: ProviderKind;
}

export interface GroupMapping {
  group_id: number;
  values: string[];
}

export type Newcomers = "nobody" | "domains" | "everybody";

export interface SignInProviderPayload {
  name: string;
  kind: ProviderKind;
  enabled: boolean;
  issuer_url: string;
  client_id: string;
  client_secret?: string;
  allow_private_address: boolean;
  newcomers: Newcomers;
  email_domains: string[];
  approve_newcomers: boolean;
  link_by_email: boolean;
  require_verified_email: boolean;
  groups_claim: string;
  admin_values: string[];
  group_mappings: GroupMapping[];
}

export interface SignInProvider extends Omit<SignInProviderPayload, "client_secret"> {
  id: number;
  redirect_url: string;
  client_secret_configured: boolean;
  /** Lists that came back in tests, by the path of their claim. */
  seen_values: Record<string, string[]>;
  last_tested_at: string | null;
  last_test_result: "" | "ok" | "failed";
  created_at: string;
  updated_at: string;
}

export interface SignInTest {
  provider_id: number;
  provider_name: string;
  claims: Record<string, unknown>;
  outcome: "signs_in" | "connects" | "new_account" | "waits" | "refused";
  reason?: string;
  email: string;
  role?: UserRole;
  role_before?: UserRole;
  last_admin: boolean;
  groups: string[];
  groups_by_hand: string[];
}

export interface Connection extends OfferedProvider {
  connected: boolean;
  email: string;
  last_used_at: string | null;
}

export interface ProviderSignOut {
  name: string;
  url: string;
}

export type ProviderAnswer = (LoginResponse & { next?: string }) | { test: SignInTest } | { connected: string };

const TRIP = "portlyn.provider-trip";
const SIGN_OUT = "portlyn.provider-sign-out";

/** A visit to a provider that was started from the dashboard and ends there again. */
export interface Trip {
  back: string;
  provider: string;
  providerId: number;
  test?: SignInTest;
  connected?: boolean;
  /** What the API answered. Its text depends on who reads it, the admin area is English. */
  error?: { code?: string; message: string };
}

function read<T>(key: string): T | null {
  try {
    return JSON.parse(sessionStorage.getItem(key) ?? "null") as T | null;
  } catch {
    return null;
  }
}

/** Leaves for the provider. The trip says where to come back to, a normal sign-in has none. */
export async function visitProvider(start: () => Promise<{ url: string }>, trip?: Trip) {
  const { url } = await start();
  if (trip) {
    sessionStorage.setItem(TRIP, JSON.stringify(trip));
  } else {
    sessionStorage.removeItem(TRIP);
  }
  window.location.assign(url);
}

/** Notes the result of a trip. Returns the page it began on. */
export function endTrip(result: Pick<Trip, "test" | "connected" | "error">) {
  const trip = read<Trip>(TRIP);
  if (!trip) return null;
  sessionStorage.setItem(TRIP, JSON.stringify({ ...trip, ...result }));
  return trip.back;
}

/** The result of the trip that began on this page. It can be read once. */
export function tripResult(back: string) {
  const trip = read<Trip>(TRIP);
  if (trip?.back !== back) return null;
  sessionStorage.removeItem(TRIP);
  return trip.test || trip.connected || trip.error ? trip : null;
}

export function rememberSignOut(provider: ProviderSignOut | null | undefined) {
  if (provider) {
    sessionStorage.setItem(SIGN_OUT, JSON.stringify(provider));
  }
}

/** Offered until the tab is closed or somebody signs in. */
export function signOutOffer() {
  return read<ProviderSignOut>(SIGN_OUT);
}

export function forgetSignOut() {
  sessionStorage.removeItem(SIGN_OUT);
}
