"use client";

import { useState } from "react";

import { OwnNetwork, useOwnNetwork } from "@/components/access/network-fields";
import { Button } from "@/components/ui/button";
import { Form, Switch, TextArea, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { TagsField } from "@/components/ui/select";
import { parseSource } from "@/lib/access-rules";
import { formatDateTime } from "@/lib/format";
import { deliveryOf, localInput, type Maintenance } from "@/lib/service-delivery";
import type { Service } from "@/lib/types";
import { isTerminal } from "./service-state";

const parseNetwork = (raw: string) => (raw.trim().startsWith("!") ? { error: `${raw.trim()} is not an IP address or CIDR range` } : parseSource(raw));

export function MaintenanceForm({ id, service, onSubmit }: { id: string; service: Service; onSubmit: (maintenance: Maintenance) => void }) {
  const saved = deliveryOf(service).maintenance;
  const [draft, setDraft] = useState(saved);
  const [until, setUntil] = useState(localInput(saved.until));
  const network = useOwnNetwork();
  const update = (next: Partial<Maintenance>) => setDraft((current) => ({ ...current, ...next }));
  return (
    <Form
      id={id}
      onSubmit={() =>
        onSubmit({
          ...draft,
          text: draft.text.trim(),
          until: until ? new Date(until).toISOString() : null,
          timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"
        })
      }
    >
      <Switch label="Show the maintenance page now" checked={draft.on} onChange={(on) => update({ on })} />
      {deliveryOf(service).redirect || isTerminal(service.kind) ? null : (
        <Switch label="Show it by itself while the target does not answer" checked={draft.when_down} onChange={(when_down) => update({ when_down })} />
      )}
      <TextArea label="Message" placeholder="None" rows={3} maxLength={2000} value={draft.text} onChange={(text) => update({ text })} />
      <TextField label="Expected end" type="datetime-local" value={until} onChange={setUntil} />
      <TagsField
        label="Networks that still get in"
        placeholder="None"
        values={draft.networks}
        onChange={(networks) => update({ networks })}
        parse={parseNetwork}
        action={<OwnNetwork network={network} values={draft.networks} onChange={(networks) => update({ networks })} />}
      />
    </Form>
  );
}

export function MaintenanceNotice({ service, busy, onEnd }: { service: Service; busy: boolean; onEnd: () => void }) {
  const { on, until } = deliveryOf(service).maintenance;
  if (!on || !service.enabled) return null;
  return (
    <Notice
      tone="warn"
      action={
        <Button busy={busy} onClick={onEnd}>
          End
        </Button>
      }
    >
      Under maintenance{until ? `, expected until ${formatDateTime(until)}` : ""}
    </Notice>
  );
}
