import type { ReactNode } from "react";

import { AuthFrame, Or } from "@/components/auth/frame";
import { lookOf, type LookForm } from "@/components/settings/auth-form";
import { AppIcon } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { TextField } from "@/components/ui/field";
import { mergeAuthUI, ownText, ssoLabel } from "@/lib/auth-ui";
import type { AuthConfigResponse } from "@/lib/types";
import styles from "./settings.module.css";

export type Scene = "login" | "loginCode" | "service" | "serviceSso" | "pin" | "email" | "emailCode" | "denied";

const SERVICE = "Immich";
const HOST = "photos.example.com";

function Sample({ label, action }: { label: string; action?: ReactNode }) {
  return <TextField label={label} action={action} value="" onChange={() => undefined} readOnly large />;
}

/** What visitors see with the values of the form. It cannot be used or reached with the keyboard. */
export function SignInPreview({
  form,
  scene,
  sso,
  codes,
  provider
}: {
  form: LookForm;
  scene: Scene;
  sso: boolean;
  codes: boolean;
  provider: string;
}) {
  const ui = mergeAuthUI(lookOf(form));
  const config = { ui, oidc_label: provider } as AuthConfigResponse;
  const main = (text: string) => (
    <Button variant="primary" wide>
      {text}
    </Button>
  );
  const signIn = ownText(ui, "login_password_label", "Sign in");
  const ofService = { ui, branded: true, icon: <AppIcon hints={[SERVICE]} large /> };
  const ownTitle = ownText(ui, "route_login_title", "");
  const note = ui.route_login_subtitle.trim() || (ownTitle ? `${SERVICE}, ${HOST}` : HOST);

  const account = (submit: string, single: string) => (
    <>
      {sso ? (
        <>
          <Button wide>{single}</Button>
          <Or />
        </>
      ) : null}
      <Sample label="Email" />
      <Sample
        label="Password"
        action={codes ? <Button variant="link">{ownText(ui, "login_otp_request_label", "Email me a code")}</Button> : null}
      />
      {main(submit)}
      <Button wide>Use a passkey</Button>
    </>
  );

  const scenes: Record<Scene, () => ReactNode> = {
    login: () => (
      <AuthFrame ui={ui} title={ownText(ui, "login_title", "Sign in")} note={ui.login_subtitle.trim()}>
        {account(signIn, ssoLabel(config, "login_oidc_label"))}
      </AuthFrame>
    ),
    loginCode: () => (
      <AuthFrame ui={ui} title="Check your email">
        <Sample label="Code" />
        {main(ownText(ui, "login_otp_verify_label", signIn))}
      </AuthFrame>
    ),
    service: () => (
      <AuthFrame {...ofService} title={ownTitle || `Sign in to ${SERVICE}`} note={note}>
        {account(ownText(ui, "route_continue_label", signIn), ssoLabel(config, "route_oidc_label"))}
      </AuthFrame>
    ),
    serviceSso: () => (
      <AuthFrame {...ofService} title={ownTitle || `Sign in to ${SERVICE}`} note={note}>
        {main(ssoLabel(config, "route_oidc_label"))}
      </AuthFrame>
    ),
    pin: () => (
      <AuthFrame {...ofService} title={ownTitle || SERVICE} note={note}>
        <Sample label="PIN" />
        {main(ownText(ui, "route_pin_label", "Open"))}
      </AuthFrame>
    ),
    email: () => (
      <AuthFrame {...ofService} title={ownTitle || SERVICE} note={note}>
        <Sample label="Email" />
        {main(ownText(ui, "route_email_send_label", "Send code"))}
      </AuthFrame>
    ),
    emailCode: () => (
      <AuthFrame {...ofService} title="Check your email">
        <Sample label="Code" />
        {main(ownText(ui, "route_email_verify_label", "Open"))}
      </AuthFrame>
    ),
    denied: () => (
      <AuthFrame
        {...ofService}
        title={ownText(ui, "forbidden_title", `You do not have access to ${SERVICE}`)}
        note={ownText(ui, "forbidden_subtitle", "")}
      >
        {main("Sign in with another account")}
        <Button wide>{ownText(ui, "forbidden_retry_label", "Try again")}</Button>
      </AuthFrame>
    )
  };

  return (
    <div className={styles.preview} inert aria-hidden>
      {scenes[scene]()}
    </div>
  );
}
