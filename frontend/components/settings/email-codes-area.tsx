import { useState } from "react";

import { AreaPanel } from "@/components/settings/area-panel";
import type { AuthArea } from "@/components/settings/auth-form";
import { wholeNumber } from "@/components/settings/use-settings-form";
import { LinkButton } from "@/components/ui/button";
import { FieldRow, Switch, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";

const SECONDS = "60 to 86400 seconds";

export function EmailCodesArea({ settings, form, update, save, busy }: AuthArea) {
  const [checked, setChecked] = useState(false);
  const lifetime = wholeNumber(form.otp_token_ttl_seconds, 60, 86_400);
  const limit = wholeNumber(form.otp_request_limit, 1, 100);
  const period = wholeNumber(form.otp_request_window_seconds, 60, 86_400);

  const submit = () => {
    setChecked(true);
    if (lifetime === null || limit === null || period === null) return;
    void save({
      otp_enabled: form.otp_enabled,
      otp_token_ttl_seconds: lifetime,
      otp_request_limit: limit,
      otp_request_window_seconds: period
    });
  };

  return (
    <>
      {form.otp_enabled && !(settings.smtp_enabled && settings.smtp_host) ? (
        <Notice tone="warn" action={<LinkButton href="/settings?area=email">Email server</LinkButton>}>
          Codes cannot be sent without an email server.
        </Notice>
      ) : null}
      <AreaPanel title="Email codes" busy={busy} onSave={submit}>
        <Switch
          label="Allow signing in with a code by email"
          checked={form.otp_enabled}
          onChange={(otp_enabled) => update({ otp_enabled })}
        />
        <TextField
          label="Code is valid for (seconds)"
          inputMode="numeric"
          value={form.otp_token_ttl_seconds}
          onChange={(otp_token_ttl_seconds) => update({ otp_token_ttl_seconds })}
          error={checked && lifetime === null && SECONDS}
        />
        <FieldRow>
          <TextField
            label="Codes per person"
            inputMode="numeric"
            value={form.otp_request_limit}
            onChange={(otp_request_limit) => update({ otp_request_limit })}
            error={checked && limit === null && "1 to 100"}
          />
          <TextField
            label="Within (seconds)"
            inputMode="numeric"
            value={form.otp_request_window_seconds}
            onChange={(otp_request_window_seconds) => update({ otp_request_window_seconds })}
            error={checked && period === null && SECONDS}
          />
        </FieldRow>
      </AreaPanel>
    </>
  );
}
