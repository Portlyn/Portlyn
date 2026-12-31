import { homeFor } from "@/lib/navigation";
import { isSafeRelativePath } from "@/lib/safe-redirect";
import type { UserRole } from "@/lib/types";

export function sanitizeNextPath(raw: string | null | undefined): string | null {
  const value = raw?.trim() ?? "";
  return isSafeRelativePath(value) ? value : null;
}

/** Where to go after signing in. "/" stands for the start page of the role. */
export function landingPath(next: string | null | undefined, role: UserRole) {
  const path = sanitizeNextPath(next);
  return path && path !== "/" ? path : homeFor(role);
}
