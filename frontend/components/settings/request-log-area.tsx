import { useState } from "react";

import { formatDay } from "@/components/logs/format";
import { AreaPanel } from "@/components/settings/area-panel";
import { type SettingsForm, wholeNumber } from "@/components/settings/use-settings-form";
import { LinkButton } from "@/components/ui/button";
import { type Choice, Choices, Switch, TextField } from "@/components/ui/field";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import { formatBytes } from "@/lib/port-forwards";

type Addresses = "full" | "short" | "none";

export interface RequestLogSettings {
  enabled: boolean;
  days: number;
  addresses: Addresses;
  traffic_limit_gb: number;
  stored_bytes: number;
  stored_since?: string;
}

const addressChoices: Choice<Addresses>[] = [
  { value: "full", label: "Complete" },
  { value: "short", label: "Shortened, like 203.0.113.0/24" },
  { value: "none", label: "Not at all" }
];

export function toRequestLogForm(settings: RequestLogSettings) {
  return {
    enabled: settings.enabled,
    days: String(settings.days),
    addresses: settings.addresses,
    traffic_limit_gb: settings.traffic_limit_gb > 0 ? String(settings.traffic_limit_gb) : ""
  };
}

export function RequestLogArea({
  settings,
  form,
  update,
  save,
  busy
}: SettingsForm<RequestLogSettings, ReturnType<typeof toRequestLogForm>>) {
  const [checked, setChecked] = useState(false);
  const days = wholeNumber(form.days, 1, 365);
  const limit = form.traffic_limit_gb.trim() === "" ? 0 : wholeNumber(form.traffic_limit_gb, 0, 10_000_000);

  return (
    <>
      <AreaPanel
        title="Request log"
        busy={busy}
        onSave={() => {
          setChecked(true);
          if (days !== null) void save({ enabled: form.enabled, days, addresses: form.addresses });
        }}
      >
        <Switch label="Keep a log of requests" checked={form.enabled} onChange={(enabled) => update({ enabled })} />
        <TextField
          label="Keep for (days)"
          inputMode="numeric"
          value={form.days}
          onChange={(value) => update({ days: value })}
          error={checked && days === null && "1 to 365 days"}
        />
        <Choices label="Addresses of visitors" value={form.addresses} options={addressChoices} onChange={(addresses) => update({ addresses })} />
      </AreaPanel>
      <AreaPanel
        title="Monthly traffic"
        busy={busy}
        onSave={() => {
          setChecked(true);
          if (limit !== null) void save({ traffic_limit_gb: limit });
        }}
      >
        <TextField
          label="Limit (GB)"
          hint="Alerts at 80 and 100 percent"
          inputMode="numeric"
          placeholder="No limit"
          value={form.traffic_limit_gb}
          onChange={(traffic_limit_gb) => update({ traffic_limit_gb })}
          error={checked && limit === null && "A whole number"}
        />
      </AreaPanel>
      <Panel>
        <PanelHead title="Right now">
          <LinkButton href="/access-log">Open log</LinkButton>
        </PanelHead>
        <Facts
          items={[["Stored", settings.stored_since ? `${formatBytes(settings.stored_bytes)} since ${formatDay(settings.stored_since)}` : "Nothing"]]}
        />
      </Panel>
    </>
  );
}
