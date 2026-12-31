import { Status } from "@/components/ui/status";
import type { User } from "@/lib/types";

export function UserStatus({ user }: { user: User }) {
  if (user.awaiting_approval) {
    return <Status tone="wait">Waiting</Status>;
  }
  return <Status tone={user.active ? "ok" : "off"}>{user.active ? "Active" : "Deactivated"}</Status>;
}
