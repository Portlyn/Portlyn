import { ApiError, apiFetch } from "@/lib/api";
import { t } from "@/lib/language";
import type { LoginResponse } from "@/lib/types";

/** Nobody is signed in on these pages, a refusal must not lead to the sign-in page. */
const open = { auth: false, handleUnauthorized: false };

const withCode = (code: string) => ({ "X-Setup-Code": code });

export const checkCode = (code: string) => apiFetch<{ fixed_address: string }>("/api/v1/setup", { headers: withCode(code) }, open);

export const startNew = (code: string, account: { address: string; email: string; password: string }) =>
  apiFetch<{ email: string }>("/api/v1/setup", { method: "POST", headers: withCode(code), body: JSON.stringify(account) }, open);

export function restoreBackup(code: string, file: File, passphrase: string) {
  const body = new FormData();
  // The server reads the form as a stream and needs the passphrase first.
  body.append("passphrase", passphrase);
  body.append("file", file);
  return apiFetch<{ records: number }>("/api/v1/setup/restore", { method: "POST", headers: withCode(code), body }, open);
}

export const rescue = (token: string, password: string) =>
  apiFetch<LoginResponse>("/api/v1/auth/rescue", { method: "POST", body: JSON.stringify({ token, password }) }, open);

export type SetupState = "open" | "wrong-code" | "done";

/** What the answer to the code says about the hub. A hub that is set up does not know the address anymore. */
export function setupState(err: unknown): SetupState | null {
  if (!(err instanceof ApiError)) return null;
  if (err.code === "invalid_setup_code") return "wrong-code";
  return err.status === 404 ? "done" : null;
}

/** Resolves once the hub runs with the new settings. */
export async function waitForHub(ready: () => Promise<unknown>, pause = 700, tries = 130) {
  for (let i = 0; i < tries; i += 1) {
    try {
      await ready();
      return;
    } catch {
      await new Promise((resolve) => setTimeout(resolve, pause));
    }
  }
  throw new Error(t("start.notBack"));
}
