import { t } from "@/lib/language";

/** The server stores at most 72 bytes of a password. */
export function newPasswordProblem(password: string) {
  if (password.length < 8) return t("password.length");
  return new TextEncoder().encode(password).length > 72 ? t("password.tooLong") : null;
}
