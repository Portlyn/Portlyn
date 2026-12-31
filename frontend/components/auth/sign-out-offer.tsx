import { useState } from "react";

import { ExternalButton } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { useT } from "@/lib/language";
import { signOutOffer } from "@/lib/sign-in-providers";

/** Signing out here leaves the session at the provider, which signs in again without asking. */
export function SignOutOffer() {
  const t = useT();
  const [provider] = useState(signOutOffer);
  if (!provider) {
    return null;
  }
  return (
    <Notice tone="plain" action={<ExternalButton href={provider.url}>{t("sso.signOutThere")}</ExternalButton>}>
      {t("sso.stillSignedIn", { provider: provider.name })}
    </Notice>
  );
}
