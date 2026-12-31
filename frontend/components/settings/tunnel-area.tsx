import { useState } from "react";

import { tunnelProblem } from "@/components/nodes/tunnel-problem";
import { AreaPanel } from "@/components/settings/area-panel";
import { type SettingsForm, wholeNumber } from "@/components/settings/use-settings-form";
import { FieldRow, Switch, TextField } from "@/components/ui/field";
import { CopyLine, Notice } from "@/components/ui/notice";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import type { TunnelSettings } from "@/lib/types";

export function toTunnelForm(settings: TunnelSettings) {
  return {
    enabled: settings.enabled,
    server_endpoint: settings.server_endpoint || "",
    listen_port: String(settings.listen_port || 51_820),
    cidr: settings.cidr || "10.42.0.0/16"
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
  const [refused, setRefused] = useState<ReturnType<typeof tunnelProblem>>(null);
  const port = wholeNumber(form.listen_port, 1, 65_535);
  const noEndpoint = form.enabled && !form.server_endpoint.trim();
  const change = (next: Partial<typeof form>) => {
    setRefused(null);
    update(next);
  };
  const problem = (setting: string) => refused?.setting === setting && refused.text;

  const submit = () => {
    setChecked(true);
    if (port === null || noEndpoint) return;
    const payload = { enabled: form.enabled, server_endpoint: form.server_endpoint, listen_port: port, cidr: form.cidr };
    void save(payload, (err) => {
      const next = tunnelProblem(err);
      setRefused(next);
      return next !== null;
    });
  };

  return (
    <>
      {settings.enabled && settings.error ? <Notice>The tunnel is not running, {settings.error}.</Notice> : null}
      <AreaPanel title="Tunnel for nodes" busy={busy} onSave={submit}>
        <Switch
          label="Connect nodes through a WireGuard tunnel"
          checked={form.enabled}
          onChange={(enabled) => change({ enabled })}
        />
        <TextField
          label="Public address"
          hint="Nodes connect here, with the port if it differs"
          placeholder="vpn.example.com:51820"
          value={form.server_endpoint}
          onChange={(server_endpoint) => change({ server_endpoint })}
          error={(checked && noEndpoint && "Needed so nodes can find this server") || problem("address")}
        />
        <FieldRow>
          {settings.port_fixed ? null : (
            <TextField
              label="UDP port on this server"
              inputMode="numeric"
              value={form.listen_port}
              onChange={(listen_port) => change({ listen_port })}
              error={(checked && port === null && "1 to 65535") || problem("port")}
            />
          )}
          <TextField
            label="Network in the tunnel"
            value={form.cidr}
            onChange={(cidr) => change({ cidr })}
            error={problem("network")}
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
