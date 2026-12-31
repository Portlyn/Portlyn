import type { ReactNode } from "react";

import { AuthFrame, Or } from "@/components/auth/frame";
import { lookOf, type TextsForm } from "@/components/settings/auth-form";
import { AppIcon } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { TextField } from "@/components/ui/field";
import { type LocalUI, mergeAuthUI, ownText, ssoLabel } from "@/lib/auth-ui";
import { type Speech, SpeechContext, t as englishText } from "@/lib/language";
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
  speech,
  scene,
  sso,
  codes,
  provider
}: {
  form: TextsForm;
  /** Null shows the texts for all languages. */
  speech: Speech | null;
  scene: Scene;
  sso: boolean;
  codes: boolean;
  provider: string;
}) {
  const t = speech?.t ?? englishText;
  const ui: LocalUI = { ...mergeAuthUI(lookOf(form)), own: speech ? form.auth_texts[speech.language] : undefined };
  const config = { ui, oidc_label: provider } as AuthConfigResponse;
  const main = (text: string) => (
    <Button variant="primary" wide>
      {text}
    </Button>
  );
  const signIn = ownText(ui, "login_password_label", t("signIn.button"));
  const ofService = { ui, branded: true, icon: <AppIcon hints={[SERVICE]} large /> };
  const ownTitle = ownText(ui, "route_login_title", "");
  const note = ownText(ui, "route_login_subtitle", "") || (ownTitle ? `${SERVICE}, ${HOST}` : HOST);

  const account = (submit: string, single: string) => (
    <>
      {sso ? (
        <>
          <Button wide>{single}</Button>
          <Or />
        </>
      ) : null}
      <Sample label={t("signIn.email")} />
      <Sample
        label={t("signIn.password")}
        action={codes ? <Button variant="link">{ownText(ui, "login_otp_request_label", t("signIn.emailCode"))}</Button> : null}
      />
      {main(submit)}
      <Button wide>{t("signIn.passkey")}</Button>
    </>
  );

  const scenes: Record<Scene, () => ReactNode> = {
    login: () => (
      <AuthFrame ui={ui} title={ownText(ui, "login_title", t("signIn.title"))} note={ownText(ui, "login_subtitle", "")}>
        {account(signIn, ssoLabel(config, "login_oidc_label", t))}
      </AuthFrame>
    ),
    loginCode: () => (
      <AuthFrame ui={ui} title={t("code.title")}>
        <Sample label={t("code.label")} />
        {main(ownText(ui, "login_otp_verify_label", signIn))}
      </AuthFrame>
    ),
    service: () => (
      <AuthFrame {...ofService} title={ownTitle || t("service.signInTo", { service: SERVICE })} note={note}>
        {account(ownText(ui, "route_continue_label", signIn), ssoLabel(config, "route_oidc_label", t))}
      </AuthFrame>
    ),
    serviceSso: () => (
      <AuthFrame {...ofService} title={ownTitle || t("service.signInTo", { service: SERVICE })} note={note}>
        {main(ssoLabel(config, "route_oidc_label", t))}
      </AuthFrame>
    ),
    pin: () => (
      <AuthFrame {...ofService} title={ownTitle || SERVICE} note={note}>
        <Sample label={t("service.pin")} />
        {main(ownText(ui, "route_pin_label", t("service.open")))}
      </AuthFrame>
    ),
    email: () => (
      <AuthFrame {...ofService} title={ownTitle || SERVICE} note={note}>
        <Sample label={t("signIn.email")} />
        {main(ownText(ui, "route_email_send_label", t("code.send")))}
      </AuthFrame>
    ),
    emailCode: () => (
      <AuthFrame {...ofService} title={t("code.title")}>
        <Sample label={t("code.label")} />
        {main(ownText(ui, "route_email_verify_label", t("service.open")))}
      </AuthFrame>
    ),
    denied: () => (
      <AuthFrame
        {...ofService}
        title={ownText(ui, "forbidden_title", t("service.noAccessTo", { service: SERVICE }))}
        note={ownText(ui, "forbidden_subtitle", "")}
      >
        {main(t("service.switchAccount"))}
        <Button wide>{ownText(ui, "forbidden_retry_label", t("action.retry"))}</Button>
      </AuthFrame>
    )
  };

  return (
    <div className={styles.preview} inert aria-hidden>
      <SpeechContext value={speech}>{scenes[scene]()}</SpeechContext>
    </div>
  );
}
