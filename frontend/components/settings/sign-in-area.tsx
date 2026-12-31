import { useState } from "react";

import { useAuthConfig } from "@/components/auth/use-auth-config";
import { AreaPanel, FieldGroup } from "@/components/settings/area-panel";
import { type AuthArea, type LookForm, lookPayload, standardColors } from "@/components/settings/auth-form";
import { ColorField, isColor } from "@/components/settings/color-field";
import { type Scene, SignInPreview } from "@/components/settings/sign-in-preview";
import { Button } from "@/components/ui/button";
import { FieldRow, Segments, TextField } from "@/components/ui/field";
import styles from "./settings.module.css";

type Key = keyof LookForm;
type Page = "login" | "service" | "denied";

interface Text {
  key: Key;
  label: string;
  /** Used as long as the field is empty. */
  standard: string;
  scene: Scene;
}

const colors: Array<[Key, string]> = [
  ["auth_button_color", "Main button"],
  ["auth_panel_color", "Other buttons"],
  ["auth_background_color", "Background"],
  ["auth_background_accent", "Background at the top"],
  ["auth_text_color", "Text"],
  ["auth_muted_text_color", "Quiet text"]
];

const pages: Array<{ value: Page; label: string }> = [
  { value: "login", label: "Dashboard" },
  { value: "service", label: "Service" },
  { value: "denied", label: "No access" }
];

const textsFor = (provider: string): Record<Page, Text[]> => ({
  login: [
    { key: "auth_login_title", label: "Title", standard: "Sign in", scene: "login" },
    { key: "auth_login_subtitle", label: "Text below", standard: "None", scene: "login" },
    { key: "auth_login_password_label", label: "Main button", standard: "Sign in", scene: "login" },
    { key: "auth_login_oidc_label", label: "Single sign-on", standard: `Continue with ${provider}`, scene: "login" },
    { key: "auth_login_otp_request_label", label: "Ask for a code", standard: "Email me a code", scene: "login" },
    { key: "auth_login_otp_verify_label", label: "Confirm the code", standard: "Sign in", scene: "loginCode" }
  ],
  service: [
    { key: "auth_route_login_title", label: "Title", standard: "Sign in to (service)", scene: "service" },
    { key: "auth_route_login_subtitle", label: "Text below", standard: "Address of the service", scene: "service" },
    { key: "auth_route_continue_label", label: "Main button", standard: "Sign in", scene: "service" },
    { key: "auth_route_oidc_label", label: "Single sign-on", standard: `Continue with ${provider}`, scene: "serviceSso" },
    { key: "auth_route_pin_label", label: "Confirm the PIN", standard: "Open", scene: "pin" },
    { key: "auth_route_email_send_label", label: "Ask for a code", standard: "Send code", scene: "email" },
    { key: "auth_route_email_verify_label", label: "Confirm the code", standard: "Open", scene: "emailCode" }
  ],
  denied: [
    { key: "auth_forbidden_title", label: "Title", standard: "You do not have access to (service)", scene: "denied" },
    { key: "auth_forbidden_subtitle", label: "Text below", standard: "None", scene: "denied" },
    { key: "auth_forbidden_retry_label", label: "Second button", standard: "Try again", scene: "denied" }
  ]
});

export function SignInArea({ form, update, save, busy }: AuthArea) {
  const [page, setPage] = useState<Page>("login");
  const [scene, setScene] = useState<Scene>("login");
  const providers = useAuthConfig()?.providers ?? [];
  const provider = providers[0]?.name ?? "SSO";
  const [title, note, ...buttons] = textsFor(provider)[page];
  const set = (key: Key, value: string) => update({ [key]: value } as Partial<LookForm>);

  const text = ({ key, label, standard, scene: target }: Text) => (
    <TextField
      key={key}
      label={label}
      placeholder={standard}
      maxLength={255}
      value={form[key]}
      onFocus={() => setScene(target)}
      onChange={(value) => set(key, value)}
    />
  );

  const submit = () => {
    if (colors.every(([key]) => !form[key].trim() || isColor(form[key]))) {
      void save(lookPayload(form));
    }
  };

  return (
    <AreaPanel
      title="Sign-in page"
      busy={busy}
      onSave={submit}
      aside={<SignInPreview form={form} scene={scene} sso={providers.length > 0} codes={form.otp_enabled} provider={provider} />}
    >
      <FieldRow>
        <TextField label="Name" value={form.auth_brand_name} onChange={(value) => set("auth_brand_name", value)} />
        <TextField
          label="Logo"
          hint="A path on this server, other servers are blocked"
          value={form.auth_logo_url}
          onChange={(value) => set("auth_logo_url", value)}
        />
      </FieldRow>
      <FieldGroup
        title="Colours"
        action={
          colors.some(([key]) => form[key] !== standardColors[key]) ? (
            <Button variant="link" className={styles.groupAction} onClick={() => update(standardColors)}>
              Use standard colours
            </Button>
          ) : null
        }
      >
        <div className={styles.colors}>
          {colors.map(([key, label]) => (
            <ColorField key={key} label={label} value={form[key]} onChange={(value) => set(key, value)} />
          ))}
        </div>
      </FieldGroup>
      <FieldGroup title="Texts">
        <div>
          <Segments
            label="Page"
            value={page}
            options={pages}
            onChange={(next) => {
              setPage(next);
              setScene(next);
            }}
          />
        </div>
        {text(title)}
        {text(note)}
        <FieldRow>{buttons.map(text)}</FieldRow>
      </FieldGroup>
    </AreaPanel>
  );
}
