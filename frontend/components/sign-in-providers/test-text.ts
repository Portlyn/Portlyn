import type { Tone } from "@/components/ui/status";
import type { SignInTest } from "@/lib/sign-in-providers";

const refusals: Record<string, string> = {
  no_account: "There is no account with this address, and nobody new gets one.",
  no_email: "The provider sent no email address.",
  email_domain_not_allowed: "Only other email domains are let in.",
  email_not_verified: "The provider does not say that the email address is confirmed.",
  oidc_link_denied: "There is an account with this address that is not connected. Its owner can connect it under Account and security.",
  invitation_open: "This address has an open invitation. Its link sets up the account.",
  inactive_user: "This account is turned off."
};

export function outcomeOf(test: SignInTest): { tone: Tone; title: string; text?: string } {
  switch (test.outcome) {
    case "signs_in":
      return { tone: "ok", title: `Signs in as ${test.email}` };
    case "connects":
      return { tone: "ok", title: `Signs in as ${test.email} and connects the account` };
    case "new_account":
      return { tone: "ok", title: `Gets a new account for ${test.email}` };
    case "waits":
      return { tone: "wait", title: `The account for ${test.email} waits for approval` };
    default:
      return { tone: "bad", title: "Is not let in", text: refusals[test.reason ?? ""] };
  }
}

const names = { admin: "Admin", viewer: "Viewer" };

export function roleOf({ role, role_before: before, last_admin: last }: SignInTest) {
  if (!role) return "";
  if (last) return "Admin, kept because there is no other";
  return before && before !== role ? `${names[role]}, until now ${names[before]}` : names[role];
}

export function claimText(value: unknown): string {
  if (Array.isArray(value)) return value.map(claimText).join(", ") || "Empty";
  if (value === null || value === "") return "Empty";
  return typeof value === "object" ? JSON.stringify(value) : String(value);
}
