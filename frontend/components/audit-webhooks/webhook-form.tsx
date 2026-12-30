"use client";

import { useState } from "react";

import { chooseEvents, DEFAULT_EVENTS, eventLabels, formatLabels, parseURL } from "@/components/audit-webhooks/webhooks";
import { Form, Switch, TextField } from "@/components/ui/field";
import { MultiSelect, Select } from "@/components/ui/select";
import type { AuditWebhook } from "@/lib/types";

export type WebhookPayload = Pick<AuditWebhook, "name" | "url" | "format" | "event_types" | "active">;

function isWebURL(value: string) {
  const url = parseURL(value);
  return url !== null && ["http:", "https:"].includes(url.protocol);
}

export function WebhookForm({
  id,
  item,
  onSubmit
}: {
  id: string;
  item: AuditWebhook | null;
  onSubmit: (payload: WebhookPayload) => void;
}) {
  const [draft, setDraft] = useState<WebhookPayload>(() => ({
    name: item?.name ?? "",
    url: item?.url ?? "",
    format: item?.format ?? "generic",
    event_types: item ? (item.event_types ?? []) : ["*"],
    active: item?.active ?? true
  }));
  const [checked, setChecked] = useState(false);
  const update = (next: Partial<WebhookPayload>) => setDraft((current) => ({ ...current, ...next }));

  const events = [...new Set([...Object.keys(eventLabels), ...draft.event_types])];
  const errors = {
    name: draft.name.trim().length < 2 ? "At least 2 characters" : null,
    url: isWebURL(draft.url.trim()) ? null : "An address that starts with https://"
  };

  const submit = () => {
    if (errors.name || errors.url) {
      setChecked(true);
      return;
    }
    onSubmit({ ...draft, name: draft.name.trim(), url: draft.url.trim() });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField label="Name" value={draft.name} onChange={(name) => update({ name })} error={checked && errors.name} />
      <TextField
        label="URL"
        type="url"
        placeholder="https://example.com/hook"
        value={draft.url}
        onChange={(url) => update({ url })}
        error={checked && errors.url}
        autoComplete="off"
        spellCheck={false}
      />
      <Select
        label="Format"
        value={draft.format}
        onChange={(format) => update({ format: format as AuditWebhook["format"] })}
        options={Object.entries(formatLabels).map(([value, label]) => ({ value, label }))}
      />
      <MultiSelect
        label="Events"
        placeholder={DEFAULT_EVENTS}
        values={draft.event_types}
        onChange={(next) => update({ event_types: chooseEvents(draft.event_types, next) })}
        options={events.map((value) => ({ value, label: eventLabels[value] ?? value }))}
      />
      {item ? <Switch label="Active" checked={draft.active} onChange={(active) => update({ active })} /> : null}
    </Form>
  );
}
