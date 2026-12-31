import { useState } from "react";

import { AreaPanel } from "@/components/settings/area-panel";
import { type SettingsForm, wholeNumber } from "@/components/settings/use-settings-form";
import { FieldRow, Switch, TextField } from "@/components/ui/field";
import { CopyLine } from "@/components/ui/notice";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import type { TunnelSettings } from "@/lib/types";

export function toTunnelForm(settings: TunnelSettings) {
  return {
    enabled: settings.enabled,
    server_endpoint: settings.server_endpoint || "",
    listen_port: String(settings.listen_port || 51_820),
    cidr: settings.cidr || "10.42.0.0/16",
    server_tunnel_ip: settings.server_tunnel_ip || "10.42.0.1"
  };
}

export function TunnelArea({
  settings,
  form,
  update,
  save,
  busy
}: SettingsForm<TunnelSettings, ReturnType<typeof toTunnelForm>>) {
  const [checked, setChecked] = useState(false);
  const port = wholeNumber(form.listen_port, 1, 65_535);
  const noEndpoint = form.enabled && !form.server_endpoint.trim();

  const submit = () => {
    setChecked(true);
    if (port === null || noEndpoint) return;
    void save({
      enabled: form.enabled,
      server_endpoint: form.server_endpoint,
      listen_port: port,
      cidr: form.cidr,
      server_tunnel_ip: form.server_tunnel_ip
    });
  };

  return (
    <>
      <AreaPanel title="Tunnel for nodes" busy={busy} onSave={submit}>
        <Switch
          label="Connect nodes through a WireGuard tunnel"
          checked={form.enabled}
          onChange={(enabled) => update({ enabled })}
        />
        <TextField
          label="Public address"
          hint="Nodes connect here, with the port if it differs"
          placeholder="vpn.example.com:51820"
          value={form.server_endpoint}
          onChange={(server_endpoint) => update({ server_endpoint })}
          error={checked && noEndpoint && "Needed so nodes can find this server"}
        />
        <TextField
          label="UDP port on this server"
          inputMode="numeric"
          value={form.listen_port}
          onChange={(listen_port) => update({ listen_port })}
          error={checked && port === null && "1 to 65535"}
        />
        <FieldRow>
          <TextField label="Network in the tunnel" value={form.cidr} onChange={(cidr) => update({ cidr })} />
          <TextField
            label="Address of this server in it"
            value={form.server_tunnel_ip}
            onChange={(server_tunnel_ip) => update({ server_tunnel_ip })}
          />
        </FieldRow>
      </AreaPanel>
      {settings.configured ? (
        <Panel>
          <PanelHead title="Right now" />
          <Facts
            items={[
              ["Nodes", `${settings.connected_peer_count} of ${settings.configured_peer_count} connected`],
              ["Public key", <CopyLine key="key" value={settings.server_public_key ?? ""} label="Copy public key" />]
            ]}
          />
        </Panel>
      ) : null}
    </>
  );
}
