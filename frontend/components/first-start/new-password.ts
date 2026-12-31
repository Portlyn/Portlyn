/** The server stores at most 72 bytes of a password. */
export function newPasswordProblem(password: string) {
  if (password.length < 8) return "At least 8 characters";
  return new TextEncoder().encode(password).length > 72 ? "At most 72 characters" : null;
}
