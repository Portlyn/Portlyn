import { useState } from "react";

import { AreaPanel, FieldGroup } from "@/components/settings/area-panel";
import type { AuthArea } from "@/components/settings/auth-form";
import { FieldRow, PasswordField, Switch, TextField } from "@/components/ui/field";
import { TagsField } from "@/components/ui/select";
import type { TagParseResult } from "@/lib/access-rules";

function parseDomain(raw: string): TagParseResult {
  const value = raw.trim().replace(/^@/, "").toLowerCase();
  return /^([a-z0-9-]+\.)+[a-z0-9-]{2,}$/.test(value) ? { value } : { error: `${raw} is not a domain` };
}

export function SsoArea({ settings, form, update, save, busy }: AuthArea) {
  const [checked, setChecked] = useState(false);
  const base = form.frontend_base_url.replace(/\/+$/, "") || "https://portlyn.example.com";
  const missing = (value: string) => checked && form.oidc_enabled && !value.trim() && "Needed for single sign-on";
  const hasSecret = settings.oidc_client_secret_configured || form.oidc_client_secret.trim() !== "";

  const submit = () => {
    setChecked(true);
    const complete = [form.oidc_issuer_url, form.oidc_client_id, form.oidc_redirect_url].every((value) => value.trim()) && hasSecret;
    if (form.oidc_enabled && !complete) return;
    void save({
      oidc_enabled: form.oidc_enabled,
      oidc_issuer_url: form.oidc_issuer_url,
      oidc_client_id: form.oidc_client_id,
      oidc_client_secret: form.oidc_client_secret,
      oidc_redirect_url: form.oidc_redirect_url,
      oidc_allowed_email_domains: form.oidc_allowed_email_domains,
      oidc_admin_role_claim_path: form.oidc_admin_role_claim_path,
      oidc_admin_role_value: form.oidc_admin_role_value,
      oidc_provider_label: form.oidc_provider_label,
      oidc_allow_email_linking: form.oidc_allow_email_linking,
      oidc_require_verified_email: form.oidc_require_verified_email,
      local_login_disabled: form.oidc_enabled && form.local_login_disabled
    });
  };

  return (
    <AreaPanel title="Single sign-on" busy={busy} onSave={submit}>
      <Switch label="Allow single sign-on" checked={form.oidc_enabled} onChange={(oidc_enabled) => update({ oidc_enabled })} />
      <FieldGroup title="Provider">
        <TextField
          label="Name"
          placeholder="SSO"
          value={form.oidc_provider_label}
          onChange={(oidc_provider_label) => update({ oidc_provider_label })}
        />
        <TextField
          label="Issuer address"
          type="url"
          placeholder="https://auth.example.com/realms/home"
          value={form.oidc_issuer_url}
          onChange={(oidc_issuer_url) => update({ oidc_issuer_url })}
          error={missing(form.oidc_issuer_url)}
        />
        <FieldRow>
          <TextField
            label="Client ID"
            value={form.oidc_client_id}
            onChange={(oidc_client_id) => update({ oidc_client_id })}
            error={missing(form.oidc_client_id)}
          />
          <PasswordField
            label="Client secret"
            autoComplete="new-password"
            placeholder={settings.oidc_client_secret_configured ? "Unchanged" : ""}
            value={form.oidc_client_secret}
            onChange={(oidc_client_secret) => update({ oidc_client_secret })}
            error={hasSecret ? null : missing(form.oidc_client_secret)}
          />
        </FieldRow>
        <TextField
          label="Redirect address"
          hint="Enter the same address at the provider"
          type="url"
          placeholder={`${base}/oidc/callback`}
          value={form.oidc_redirect_url}
          onChange={(oidc_redirect_url) => update({ oidc_redirect_url })}
          error={missing(form.oidc_redirect_url)}
        />
      </FieldGroup>
      <FieldGroup title="Accounts">
        <TagsField
          label="Allowed email domains"
          placeholder="Any, or example.com"
          values={form.oidc_allowed_email_domains}
          onChange={(oidc_allowed_email_domains) => update({ oidc_allowed_email_domains })}
          parse={parseDomain}
        />
        <FieldRow>
          <TextField
            label="Claim with the roles"
            placeholder="realm_access.roles"
            value={form.oidc_admin_role_claim_path}
            onChange={(oidc_admin_role_claim_path) => update({ oidc_admin_role_claim_path })}
          />
          <TextField
            label="Role that makes an admin"
            placeholder="None"
            value={form.oidc_admin_role_value}
            onChange={(oidc_admin_role_value) => update({ oidc_admin_role_value })}
          />
        </FieldRow>
        <Switch
          label="Connect to existing accounts with the same email"
          checked={form.oidc_allow_email_linking}
          onChange={(oidc_allow_email_linking) => update({ oidc_allow_email_linking })}
        />
        <Switch
          label="Only accept confirmed email addresses"
          hint="Refuses accounts the provider reports as not confirmed"
          checked={form.oidc_require_verified_email}
          onChange={(oidc_require_verified_email) => update({ oidc_require_verified_email })}
        />
        <Switch
          label="Turn off sign-in with password"
          hint="The emergency sign-in keeps working"
          disabled={!form.oidc_enabled}
          checked={form.oidc_enabled && form.local_login_disabled}
          onChange={(local_login_disabled) => update({ local_login_disabled })}
        />
      </FieldGroup>
    </AreaPanel>
  );
}
