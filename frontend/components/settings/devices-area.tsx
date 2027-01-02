import { useState } from "react";

import { AreaPanel } from "@/components/settings/area-panel";
import { type SettingsForm, wholeNumber } from "@/components/settings/use-settings-form";
import { Switch, TextField } from "@/components/ui/field";
import type { TunnelSettings } from "@/lib/types";

const DEFAULT_LIMIT = 5;

export function toDevicesForm(settings: TunnelSettings) {
  return {
    dns_enabled: settings.dns_enabled,
    dns_resolver: settings.dns_resolver,
    own_devices: settings.devices_per_person > 0,
    devices_per_person: String(settings.devices_per_person || DEFAULT_LIMIT)
  };
}

export function DevicesArea({ form, update, save, busy }: SettingsForm<TunnelSettings, ReturnType<typeof toDevicesForm>>) {
  const [checked, setChecked] = useState(false);
  const limit = wholeNumber(form.devices_per_person, 1, 100);

  const submit = () => {
    setChecked(true);
    if (form.own_devices && limit === null) return;
    void save({
      dns_enabled: form.dns_enabled,
      dns_resolver: form.dns_resolver.trim(),
      devices_per_person: form.own_devices ? limit : 0
    });
  };

  return (
    <AreaPanel title="Phones and laptops" busy={busy} onSave={submit}>
      <Switch label="People can add their own devices" checked={form.own_devices} onChange={(own_devices) => update({ own_devices })} />
      {form.own_devices ? (
        <TextField
          label="Devices per person"
          inputMode="numeric"
          value={form.devices_per_person}
          onChange={(devices_per_person) => update({ devices_per_person })}
          error={checked && limit === null && "1 to 100"}
        />
      ) : null}
      <Switch
        label="Open services through the tunnel by name"
        hint="Every device needs a new config after a change"
        checked={form.dns_enabled}
        onChange={(dns_enabled) => update({ dns_enabled })}
      />
      {form.dns_enabled ? (
        <TextField
          label="DNS server for all other names"
          hint="Can be a Pi-hole behind a node"
          placeholder="The one of this server"
          value={form.dns_resolver}
          onChange={(dns_resolver) => update({ dns_resolver })}
        />
      ) : null}
    </AreaPanel>
  );
}
