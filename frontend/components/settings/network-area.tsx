import { useState } from "react";

import { AreaPanel, FieldGroup } from "@/components/settings/area-panel";
import { type SettingsForm, wholeNumber } from "@/components/settings/use-settings-form";
import { PasswordField, Switch, TextField } from "@/components/ui/field";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { formatRelative } from "@/lib/format";

export interface NetworkSettings {
  geoip_db_path: string;
  geoip_available: boolean;
  crowdsec_enabled: boolean;
  crowdsec_api_url: string;
  crowdsec_api_key_configured: boolean;
  crowdsec_poll_interval_secs: number;
  crowdsec_active: boolean;
  crowdsec_ip_decisions: number;
  crowdsec_range_decisions: number;
  crowdsec_last_sync?: string;
  crowdsec_error?: string;
}

export function toNetworkForm(settings: NetworkSettings) {
  return {
    geoip_db_path: settings.geoip_db_path || "",
    crowdsec_enabled: settings.crowdsec_enabled,
    crowdsec_api_url: settings.crowdsec_api_url || "",
    crowdsec_api_key: "",
    crowdsec_poll_interval_secs: String(settings.crowdsec_poll_interval_secs || 60)
  };
}

function CrowdsecState({ settings }: { settings: NetworkSettings }) {
  if (!settings.crowdsec_enabled) return "Off";
  if (settings.crowdsec_error) return <Status tone="bad">{`Not connected, ${settings.crowdsec_error}`}</Status>;
  if (!settings.crowdsec_last_sync) return <Status tone="wait">Connecting</Status>;
  return `Blocks ${settings.crowdsec_ip_decisions} addresses and ${settings.crowdsec_range_decisions} networks, updated ${formatRelative(settings.crowdsec_last_sync)}`;
}

export function NetworkArea({
  settings,
  form,
  update,
  save,
  busy
}: SettingsForm<NetworkSettings, ReturnType<typeof toNetworkForm>>) {
  const [checked, setChecked] = useState(false);
  const interval = wholeNumber(form.crowdsec_poll_interval_secs, 10, 3600);
  const hasKey = settings.crowdsec_api_key_configured || form.crowdsec_api_key.trim() !== "";
  const missing = checked && form.crowdsec_enabled && "Needed for CrowdSec";

  const submit = () => {
    setChecked(true);
    if (interval === null || (form.crowdsec_enabled && !(form.crowdsec_api_url.trim() && hasKey))) return;
    void save({
      geoip_db_path: form.geoip_db_path,
      crowdsec_enabled: form.crowdsec_enabled,
      crowdsec_api_url: form.crowdsec_api_url,
      crowdsec_api_key: form.crowdsec_api_key,
      crowdsec_poll_interval_secs: interval
    });
  };

  return (
    <>
      <AreaPanel title="Network protection" busy={busy} onSave={submit}>
        <FieldGroup title="Countries">
          <TextField
            label="GeoIP database"
            hint="File on the server, needed to limit services to countries"
            placeholder="/data/geoip/GeoLite2-Country.mmdb"
            value={form.geoip_db_path}
            onChange={(geoip_db_path) => update({ geoip_db_path })}
          />
        </FieldGroup>
        <FieldGroup title="CrowdSec">
          <Switch
            label="Block addresses reported by CrowdSec"
            checked={form.crowdsec_enabled}
            onChange={(crowdsec_enabled) => update({ crowdsec_enabled })}
          />
          <TextField
            label="Address of the local API"
            type="url"
            placeholder="http://crowdsec:8080"
            value={form.crowdsec_api_url}
            onChange={(crowdsec_api_url) => update({ crowdsec_api_url })}
            error={form.crowdsec_api_url.trim() ? null : missing}
          />
          <PasswordField
            label="Bouncer key"
            autoComplete="new-password"
            hint={settings.crowdsec_api_key_configured ? null : "Created with: cscli bouncers add portlyn"}
            placeholder={settings.crowdsec_api_key_configured ? "Unchanged" : ""}
            value={form.crowdsec_api_key}
            onChange={(crowdsec_api_key) => update({ crowdsec_api_key })}
            error={hasKey ? null : missing}
          />
          <TextField
            label="Update every (seconds)"
            inputMode="numeric"
            value={form.crowdsec_poll_interval_secs}
            onChange={(crowdsec_poll_interval_secs) => update({ crowdsec_poll_interval_secs })}
            error={checked && interval === null && "10 to 3600 seconds"}
          />
        </FieldGroup>
      </AreaPanel>
      <Panel>
        <PanelHead title="Right now" />
        <Facts
          items={[
            [
              "GeoIP database",
              settings.geoip_available ? (
                "Loaded"
              ) : settings.geoip_db_path ? (
                <Status key="geoip" tone="bad">
                  Could not be loaded
                </Status>
              ) : (
                "None"
              )
            ],
            ["CrowdSec", <CrowdsecState key="crowdsec" settings={settings} />]
          ]}
        />
      </Panel>
    </>
  );
}
