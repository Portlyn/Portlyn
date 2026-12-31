import { useState } from "react";

import { ExternalButton } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { signOutOffer } from "@/lib/sign-in-providers";

/** Signing out here leaves the session at the provider, which signs in again without asking. */
export function SignOutOffer() {
  const [provider] = useState(signOutOffer);
  if (!provider) {
    return null;
  }
  return (
    <Notice tone="plain" action={<ExternalButton href={provider.url}>Sign out there</ExternalButton>}>
      You are still signed in to {provider.name}.
    </Notice>
  );
}
