import { useState } from "react";

import { AreaPanel, FieldGroup } from "@/components/settings/area-panel";
import type { AuthArea, AuthForm } from "@/components/settings/auth-form";
import { wholeNumber } from "@/components/settings/use-settings-form";
import { Button } from "@/components/ui/button";
import { FieldRow, Form, PasswordField, Switch, TextField } from "@/components/ui/field";
import { Panel, PanelBody, PanelHead } from "@/components/ui/panel";
import { Select } from "@/components/ui/select";
import { toast } from "@/components/ui/toast";
import { apiFetch } from "@/lib/api";
import { useAction } from "@/lib/use-action";
import styles from "./settings.module.css";

const encryptions: Array<{ value: AuthForm["smtp_encryption"]; label: string }> = [
  { value: "starttls", label: "STARTTLS" },
  { value: "implicit_tls", label: "TLS" },
  { value: "none", label: "None" }
];

export function EmailServerArea({ settings, form, update, save, busy, ownEmail }: AuthArea & { ownEmail: string }) {
  const [checked, setChecked] = useState(false);
  const port = wholeNumber(form.smtp_port, 1, 65_535);
  const missing = (value: string) => checked && form.smtp_enabled && !value.trim() && "Needed to send emails";

  const submit = () => {
    setChecked(true);
    if (port === null || (form.smtp_enabled && !(form.smtp_host.trim() && form.smtp_from_email.trim()))) return;
    void save({
      smtp_enabled: form.smtp_enabled,
      smtp_host: form.smtp_host,
      smtp_port: port,
      smtp_username: form.smtp_username,
      smtp_password: form.smtp_password,
      smtp_from_email: form.smtp_from_email,
      smtp_from_name: form.smtp_from_name,
      smtp_encryption: form.smtp_encryption,
      smtp_insecure_skip_verify: form.smtp_insecure_skip_verify
    });
  };

  return (
    <>
      <AreaPanel title="Email server" busy={busy} onSave={submit}>
        <Switch label="Send emails" checked={form.smtp_enabled} onChange={(smtp_enabled) => update({ smtp_enabled })} />
        <FieldGroup title="Server">
          <FieldRow>
            <TextField
              label="Host"
              placeholder="smtp.example.com"
              value={form.smtp_host}
              onChange={(smtp_host) => update({ smtp_host })}
              error={missing(form.smtp_host)}
            />
            <TextField
              label="Port"
              inputMode="numeric"
              value={form.smtp_port}
              onChange={(smtp_port) => update({ smtp_port })}
              error={checked && port === null && "1 to 65535"}
            />
          </FieldRow>
          <Select
            label="Encryption"
            value={form.smtp_encryption}
            options={encryptions}
            onChange={(value) => update({ smtp_encryption: (value ?? "starttls") as AuthForm["smtp_encryption"] })}
          />
          <FieldRow>
            <TextField
              label="Username"
              autoComplete="off"
              value={form.smtp_username}
              onChange={(smtp_username) => update({ smtp_username })}
            />
            <PasswordField
              label="Password"
              autoComplete="new-password"
              placeholder={settings.smtp_password_configured ? "Unchanged" : ""}
              value={form.smtp_password}
              onChange={(smtp_password) => update({ smtp_password })}
            />
          </FieldRow>
          <Switch
            label="Accept any certificate"
            hint="For servers with a self-signed certificate"
            checked={form.smtp_insecure_skip_verify}
            onChange={(smtp_insecure_skip_verify) => update({ smtp_insecure_skip_verify })}
          />
        </FieldGroup>
        <FieldGroup title="Sender">
          <FieldRow>
            <TextField
              label="Email"
              type="email"
              placeholder="portlyn@example.com"
              value={form.smtp_from_email}
              onChange={(smtp_from_email) => update({ smtp_from_email })}
              error={missing(form.smtp_from_email)}
            />
            <TextField
              label="Name"
              placeholder="Portlyn"
              value={form.smtp_from_name}
              onChange={(smtp_from_name) => update({ smtp_from_name })}
            />
          </FieldRow>
        </FieldGroup>
      </AreaPanel>
      <TestEmail ownEmail={ownEmail} />
    </>
  );
}

function TestEmail({ ownEmail }: { ownEmail: string }) {
  const [email, setEmail] = useState(ownEmail);
  const { busy, run } = useAction();

  const send = async () => {
    const sent = await run(
      () => apiFetch("/api/v1/settings/auth/test-email", { method: "POST", body: JSON.stringify({ email: email.trim() }) }),
      "The test email could not be sent."
    );
    if (sent) toast.success(`Sent to ${email.trim()}.`);
  };

  return (
    <Panel>
      <PanelHead title="Test email" />
      <PanelBody>
        <Form onSubmit={() => void send()}>
          <div className={styles.test}>
            <TextField label="Recipient" type="email" hint="Uses the saved settings" value={email} onChange={setEmail} />
            <Button type="submit" busy={busy} disabled={!email.trim()}>
              Send
            </Button>
          </div>
        </Form>
      </PanelBody>
    </Panel>
  );
}
