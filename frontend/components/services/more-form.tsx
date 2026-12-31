"use client";

import { useState } from "react";

import { FieldRow, Form, Switch, TextField } from "@/components/ui/field";
import { deliveryOf, headerProblem, wholeNumber } from "@/lib/service-delivery";
import type { Service } from "@/lib/types";
import { HeaderFields } from "./header-fields";
import { splitTarget } from "./service-state";
import styles from "./services.module.css";

const MAX_SECONDS = 86_400;
const MAX_MB = 1_048_576;
const HOSTNAME = /^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$/i;

const shown = (value: number) => (value ? String(value) : "");

export function MoreForm({ id, service, onSubmit }: { id: string; service: Service; onSubmit: (payload: Record<string, unknown>) => void }) {
  const saved = deliveryOf(service);
  const target = splitTarget(service.target_url);
  const [draft, setDraft] = useState(saved);
  const [seconds, setSeconds] = useState(shown(saved.answer_seconds));
  const [megabytes, setMegabytes] = useState(shown(saved.upload_mb));
  const [serverName, setServerName] = useState(service.upstream_server_name ?? "");
  const [checked, setChecked] = useState(false);
  const update = (next: Partial<typeof draft>) => setDraft((current) => ({ ...current, ...next }));

  const answer = wholeNumber(seconds, MAX_SECONDS);
  const upload = wholeNumber(megabytes, MAX_MB);
  const nameError = serverName.trim() && !HOSTNAME.test(serverName.trim()) ? "A host name such as nas.example.com" : null;

  const submit = () => {
    const lists = [
      [draft.request_headers, true],
      [draft.response_headers, false]
    ] as const;
    const wrong = lists.some(([rules, forApp]) =>
      rules.some((rule, index) => Object.values(headerProblem(rule, rules.slice(0, index), forApp)).some(Boolean))
    );
    if (answer === null || upload === null || nameError || wrong) {
      setChecked(true);
      return;
    }
    const { maintenance: _maintenance, redirect: _redirect, ...settings } = draft;
    const clean = (rules: typeof draft.request_headers) =>
      rules.map((rule) => ({ ...rule, name: rule.name.trim(), value: rule.remove ? "" : rule.value.trim() }));
    onSubmit({
      upstream_server_name: serverName.trim(),
      delivery: {
        ...settings,
        answer_seconds: answer,
        upload_mb: upload,
        request_headers: clean(draft.request_headers),
        response_headers: clean(draft.response_headers)
      }
    });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <FieldRow>
        <TextField
          label="Wait for an answer, seconds"
          placeholder="300"
          inputMode="numeric"
          value={seconds}
          onChange={setSeconds}
          error={checked && answer === null && `1 to ${MAX_SECONDS}`}
        />
        <TextField
          label="Largest upload, MB"
          placeholder="No limit"
          inputMode="numeric"
          value={megabytes}
          onChange={setMegabytes}
          error={checked && upload === null && `1 to ${MAX_MB}`}
        />
      </FieldRow>
      <Switch label="Compress text" checked={draft.compress} onChange={(compress) => update({ compress })} />
      <Switch
        label="Security headers"
        hint="Unless the app sends its own"
        checked={draft.security_headers}
        onChange={(security_headers) => update({ security_headers })}
      />
      <fieldset className={styles.group}>
        <legend>Connection to the target</legend>
        {service.path === "/" ? null : (
          <Switch
            label={`Keep ${service.path} in the address`}
            hint="For apps that are set up for this path"
            checked={draft.keep_path}
            onChange={(keep_path) => update({ keep_path })}
          />
        )}
        <Switch label="HTTP/2" hint="For gRPC" checked={draft.http2} onChange={(http2) => update({ http2 })} />
        {target.scheme === "https" ? (
          <TextField
            label="Host name in the TLS handshake"
            placeholder={target.host}
            value={serverName}
            onChange={setServerName}
            error={checked && nameError}
            autoCapitalize="none"
            spellCheck={false}
          />
        ) : null}
      </fieldset>
      <HeaderFields
        legend="Headers for the app"
        rules={draft.request_headers}
        onChange={(request_headers) => update({ request_headers })}
        forApp
        checked={checked}
      />
      <HeaderFields
        legend="Headers for the browser"
        rules={draft.response_headers}
        onChange={(response_headers) => update({ response_headers })}
        forApp={false}
        checked={checked}
      />
    </Form>
  );
}
