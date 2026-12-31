import type { Domain, User } from "@/lib/types";

export type SetupStep = "account" | "factor" | "domain";

/** The steps this user goes through. Without a required second factor the server is satisfied after the first one. */
export function stepsFor(user: User): SetupStep[] {
  const steps: SetupStep[] = user.must_change_password ? ["account"] : [];
  if (!user.must_change_password || (user.mfa_required_for_role && !user.mfa_enabled)) {
    steps.push("factor");
    if (user.role === "admin") {
      steps.push("domain");
    }
  }
  return steps;
}

/** Nobody may skip a second factor that the server requires for their role. */
export function maySkipFactor(user: User) {
  return !(user.mfa_required_for_role && !user.must_change_password);
}

export function hostOf(address: string) {
  try {
    return new URL(address).hostname.toLowerCase();
  } catch {
    return "";
  }
}

/** The domain from the installation: the one of the dashboard, or the only one there is. */
export function knownDomain(domains: Domain[], dashboard: string): Domain | null {
  const host = hostOf(dashboard);
  return domains.find((domain) => domain.name === host) ?? (domains.length === 1 ? domains[0] : null);
}
