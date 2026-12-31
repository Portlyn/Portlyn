"use client";

import { useSearchParams } from "next/navigation";
import { Suspense, useCallback, useEffect, useRef, useState } from "react";

import { AuthFrame, Spinner } from "@/components/auth/frame";
import { ssoMessage } from "@/components/auth/messages";
import { landingPath } from "@/components/auth/next-path";
import { SecondFactor } from "@/components/auth/second-factor";
import { useAuthConfig } from "@/components/auth/use-auth-config";
import { LinkButton } from "@/components/ui/button";
import { LoadingPage } from "@/components/ui/empty";
import { Notice } from "@/components/ui/notice";
import { finishProviderLogin } from "@/lib/auth";
import { endTrip } from "@/lib/sign-in-providers";
import type { User } from "@/lib/types";

function CallbackContent() {
  const params = useSearchParams();
  const config = useAuthConfig();
  const started = useRef(false);
  const [factor, setFactor] = useState<{ token: string; next?: string } | null>(null);
  const [error, setError] = useState<string | null>(null);

  const enter = useCallback((user: User, next?: string) => window.location.replace(landingPath(next, user.role)), []);

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    const code = params.get("code");
    const state = params.get("state");
    const fail = (message: string) => {
      const back = endTrip({ error: message });
      if (back) {
        window.location.replace(back);
      } else {
        setError(message);
      }
    };
    if (!code || !state) {
      const reason = params.get("error_description") || params.get("error");
      fail(reason ? `The provider answered: ${reason}` : "The answer of the provider is incomplete.");
      return;
    }
    finishProviderLogin(code, state)
      .then((answer) => {
        if (!("user" in answer)) {
          window.location.replace(endTrip("test" in answer ? { test: answer.test } : { connected: true }) ?? "/");
        } else if (answer.requires_mfa && answer.mfa_token) {
          setFactor({ token: answer.mfa_token, next: answer.next });
        } else {
          enter(answer.user, answer.next);
        }
      })
      .catch((err) => fail(ssoMessage(err)));
  }, [enter, params]);

  if (!config) {
    return <LoadingPage />;
  }
  const look = { ui: config.ui };
  if (factor) {
    return <SecondFactor look={look} token={factor.token} onSignedIn={(user) => enter(user, factor.next)} />;
  }
  if (error) {
    return (
      <AuthFrame {...look} title="Sign-in failed">
        <Notice>{error}</Notice>
        <LinkButton href="/login" variant="primary" wide>
          Back to sign in
        </LinkButton>
      </AuthFrame>
    );
  }
  return (
    <AuthFrame {...look} title="One moment">
      <Spinner />
    </AuthFrame>
  );
}

export default function OIDCCallbackPage() {
  return (
    <Suspense fallback={<LoadingPage />}>
      <CallbackContent />
    </Suspense>
  );
}
