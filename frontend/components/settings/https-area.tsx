import { useState } from "react";

import { AreaPanel } from "@/components/settings/area-panel";
import type { SettingsForm } from "@/components/settings/use-settings-form";
import { Switch, TextField } from "@/components/ui/field";
import { TagsField } from "@/components/ui/select";
import { parseIPAddress } from "@/lib/addresses";
import type { HTTPSSettings } from "@/lib/types";

export function toHTTPSForm(settings: HTTPSSettings) {
  return {
    redirect_http_to_https: settings.redirect_http_to_https,
    acme_email: settings.acme_email,
    public_addresses: settings.public_addresses
  };
}

export function HTTPSArea({ settings, form, update, save, busy }: SettingsForm<HTTPSSettings, ReturnType<typeof toHTTPSForm>>) {
  const [checked, setChecked] = useState(false);
  const email = form.acme_email.trim();
  const valid = email === "" || /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email);

  const submit = () => {
    setChecked(true);
    if (!valid) return;
    void save({
      public_addresses: form.public_addresses,
      ...(settings.redirect_http_to_https_fixed ? {} : { redirect_http_to_https: form.redirect_http_to_https }),
      ...(settings.acme_email_fixed ? {} : { acme_email: email })
    });
  };

  return (
    <AreaPanel title="HTTPS and certificates" busy={busy} onSave={submit}>
      <Switch
        label="Redirect to HTTPS"
        hint={settings.redirect_http_to_https_fixed ? "Fixed by REDIRECT_HTTP_TO_HTTPS on the server" : undefined}
        checked={form.redirect_http_to_https}
        onChange={(redirect_http_to_https) => update({ redirect_http_to_https })}
        disabled={settings.redirect_http_to_https_fixed}
      />
      <TextField
        label="Email for Let's Encrypt (optional)"
        type="email"
        hint={settings.acme_email_fixed ? "Fixed by ACME_EMAIL on the server" : undefined}
        value={form.acme_email}
        onChange={(acme_email) => update({ acme_email })}
        error={checked && !valid && "An address such as name@example.com"}
        disabled={settings.acme_email_fixed}
        autoComplete="off"
      />
      <TagsField
        label="Public address of this server"
        placeholder={settings.public_addresses.length === 0 && settings.detected_addresses.length > 0 ? `${settings.detected_addresses.join(", ")}, found automatically` : "203.0.113.5"}
        values={form.public_addresses}
        onChange={(public_addresses) => update({ public_addresses })}
        parse={parseIPAddress}
      />
    </AreaPanel>
  );
}
