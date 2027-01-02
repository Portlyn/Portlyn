"use client";

import { useEffect, useState } from "react";

import { AuthFrame } from "@/components/auth/frame";
import { InvitationForm } from "@/components/auth/invitation-form";
import { authMessage } from "@/components/auth/messages";
import { useAuthConfig } from "@/components/auth/use-auth-config";
import { LinkButton } from "@/components/ui/button";
import { LoadingPage } from "@/components/ui/empty";
import { ApiError } from "@/lib/api";
import { homeFor } from "@/lib/navigation";
import { useT } from "@/lib/language";
import { type OpenInvitation, openInvitation } from "@/lib/people";

export default function InvitePage() {
  const t = useT();
  const config = useAuthConfig();
  const [invitation, setInvitation] = useState<{ token: string; person: OpenInvitation } | null>(null);
  const [error, setError] = useState<unknown>(null);

  useEffect(() => {
    // The token stays behind the #, so it never shows up in a server log.
    const read = () => {
      const token = window.location.hash.slice(1);
      setInvitation(null);
      setError(null);
      if (!token) {
        setError("incomplete");
        return;
      }
      openInvitation(token)
        .then((person) => setInvitation({ token, person }))
        .catch((err) => setError(err instanceof ApiError && err.code === "validation_error" ? "incomplete" : err));
    };
    read();
    window.addEventListener("hashchange", read);
    return () => window.removeEventListener("hashchange", read);
  }, []);

  if (!config || (!invitation && !error)) {
    return <LoadingPage />;
  }
  if (!invitation) {
    return (
      <AuthFrame ui={config.ui} title={t("invite.broken")} note={error === "incomplete" ? t("invite.incomplete") : authMessage(error, t("service.noAnswer"))}>
        <LinkButton href="/login" wide>
          {t("signIn.button")}
        </LinkButton>
      </AuthFrame>
    );
  }
  const { token, person } = invitation;
  return (
    <AuthFrame ui={config.ui} title={person.name ? t("invite.welcomeName", { name: person.name }) : t("invite.welcome")} note={person.email}>
      <InvitationForm key={token} config={config} token={token} person={person} onSignedIn={(user) => window.location.replace(homeFor(user.role))} />
    </AuthFrame>
  );
}
