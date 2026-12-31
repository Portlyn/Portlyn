"use client";

import { useState } from "react";

import { eventLabels, eventsOf, formatLabels, parseURL, type Topic, topicLabels, topicOf } from "@/components/audit-webhooks/webhooks";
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
    event_types: item ? (item.event_types ?? []) : eventsOf("outages", []),
    active: item?.active ?? true
  }));
  const [topic, setTopic] = useState<Topic>(() => topicOf(draft.event_types));
  const [checked, setChecked] = useState(false);
  const update = (next: Partial<WebhookPayload>) => setDraft((current) => ({ ...current, ...next }));

  const events = [...new Set([...Object.keys(eventLabels), ...draft.event_types])];
  const errors = {
    name: draft.name.trim().length < 2 ? "At least 2 characters" : null,
    url: isWebURL(draft.url.trim()) ? null : "An address that starts with https://",
    events: topic === "own" && draft.event_types.length === 0 ? "Choose at least one" : null
  };

  const submit = () => {
    if (errors.name || errors.url || errors.events) {
      setChecked(true);
      return;
    }
    onSubmit({ ...draft, event_types: eventsOf(topic, draft.event_types), name: draft.name.trim(), url: draft.url.trim() });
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
      <Select
        label="About"
        value={topic}
        onChange={(next) => {
          setTopic(next as Topic);
          if (next === "own") update({ event_types: draft.event_types.filter((event) => event !== "*") });
        }}
        options={Object.entries(topicLabels).map(([value, label]) => ({ value, label }))}
      />
      {topic === "own" ? (
        <MultiSelect
          label="Events"
          placeholder="Choose"
          values={draft.event_types}
          onChange={(event_types) => update({ event_types })}
          options={events.map((value) => ({ value, label: eventLabels[value] ?? value }))}
          error={checked && errors.events}
        />
      ) : null}
      {item ? <Switch label="Active" checked={draft.active} onChange={(active) => update({ active })} /> : null}
    </Form>
  );
}
