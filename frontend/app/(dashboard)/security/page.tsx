"use client";

import { AuthenticatorPanel } from "@/components/security/authenticator-panel";
import { ConnectionsPanel } from "@/components/security/connections-panel";
import { PasskeysPanel } from "@/components/security/passkeys-panel";
import { PasswordPanel } from "@/components/security/password-panel";
import { Notice } from "@/components/ui/notice";
import { PageStack } from "@/components/ui/panel";
import { apiFetch } from "@/lib/api";
import { getMyMFAStatus } from "@/lib/auth";
import type { UserCredential } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

export default function SecurityPage() {
  const authenticator = useResource(getMyMFAStatus, "The authenticator could not be loaded.");
  const passkeys = useResource(() => apiFetch<UserCredential[]>("/api/v1/me/passkeys"), "Passkeys could not be loaded.");
  const missing = authenticator.data?.required_for_current_user && !authenticator.data.enabled && passkeys.data?.length === 0;

  return (
    <PageStack>
      {missing ? <Notice tone="warn">Your account needs a second factor. Set up an authenticator or add a passkey.</Notice> : null}
      <PasswordPanel />
      <AuthenticatorPanel status={authenticator.data} error={authenticator.error} reload={authenticator.reload} />
      <PasskeysPanel items={passkeys.data} error={passkeys.error} reload={passkeys.reload} />
      <ConnectionsPanel />
    </PageStack>
  );
}
