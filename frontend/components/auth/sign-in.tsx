"use client";

import { type ReactNode, useState } from "react";

import { EmailCode } from "@/components/auth/email-code";
import { AuthFrame, type FrameLook, Or } from "@/components/auth/frame";
import { askForCode } from "@/components/auth/messages";
import { signInWithPasskey } from "@/components/auth/passkeys";
import { PasswordForm } from "@/components/auth/password-form";
import { SecondFactor } from "@/components/auth/second-factor";
import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { login, requestOTP, startOIDCLogin, verifyOTP } from "@/lib/auth";
import { ownText } from "@/lib/auth-ui";
import type { AuthConfigResponse, LoginResponse, User } from "@/lib/types";

interface SignInProps {
  look: FrameLook;
  config: AuthConfigResponse;
  title: ReactNode;
  note?: ReactNode;
  /** Shown above the fields, for example a message from the owner of the service. */
  message?: ReactNode;
  submitLabel: string;
  ssoLabel: string;
  /** Path on this host that single sign-on returns to. */
  ssoNext: string;
  onSignedIn: (user: User) => void;
}

type Step = { name: "password" } | { name: "code"; sentCode?: string } | { name: "factor"; token: string };

/** Signing in with a Portlyn account, from the email to the second factor. */
export function SignIn({ look, config, title, note, message, submitLabel, ssoLabel, ssoNext, onSignedIn }: SignInProps) {
  const { ui } = config;
  const { busy, error, setError, run } = useSubmit();
  const [email, setEmail] = useState("");
  const [step, setStep] = useState<Step>({ name: "password" });
  const address = email.trim();

  const finish = (response: LoginResponse) => {
    if (response.requires_mfa && response.mfa_token) {
      setStep({ name: "factor", token: response.mfa_token });
    } else {
      onSignedIn(response.user);
    }
  };

  if (step.name === "factor") {
    return <SecondFactor look={look} token={step.token} onSignedIn={onSignedIn} />;
  }
  if (step.name === "code") {
    return (
      <EmailCode
        look={look}
        email={address}
        sentCode={step.sentCode}
        submitLabel={ownText(ui, "login_otp_verify_label", submitLabel)}
        request={() => askForCode(() => requestOTP(address))}
        verify={async (code) => finish(await verifyOTP(address, code))}
        onBack={() => setStep({ name: "password" })}
      />
    );
  }

  const local = !config.local_login_disabled;
  return (
    <AuthFrame {...look} title={title} note={note}>
      {message}
      {config.oidc_enabled ? (
        <Button
          wide
          variant={local ? "default" : "primary"}
          busy={busy === "sso"}
          onClick={() => void run("sso", () => startOIDCLogin(ssoNext), "Single sign-on could not be started.")}
        >
          {ssoLabel}
        </Button>
      ) : null}
      {config.oidc_enabled && local ? <Or /> : null}
      {local ? (
        <PasswordForm
          email={email}
          onEmail={(value) => {
            setEmail(value);
            setError(null);
          }}
          submitLabel={submitLabel}
          codeLabel={ownText(ui, "login_otp_request_label", "Email me a code")}
          busy={busy}
          error={error}
          onPassword={(password) =>
            void run("password", async () => finish(await login(address, password)), "You could not be signed in. Try again.")
          }
          onPasskey={
            config.passkeys_here
              ? () =>
                  void run("passkey", async () => finish(await signInWithPasskey(address)), "The passkey could not be used. Try again.")
              : undefined
          }
          onCode={
            config.otp_enabled
              ? () =>
                  void run(
                    "code",
                    async () => setStep({ name: "code", sentCode: await askForCode(() => requestOTP(address)) }),
                    "The code could not be requested."
                  )
              : undefined
          }
        />
      ) : error ? (
        <Notice>{error}</Notice>
      ) : null}
    </AuthFrame>
  );
}
