"use client";

import { useState } from "react";

import { credentialErrors, credentials, providerTypes } from "@/components/dns-providers/providers";
import { Button } from "@/components/ui/button";
import { Form, PasswordField, Switch, TextField } from "@/components/ui/field";
import { Select } from "@/components/ui/select";
import type { DNSProvider, DNSProviderPayload, DNSProviderType } from "@/lib/types";

export type ProviderRequest = Omit<DNSProviderPayload, "config"> & { config?: Record<string, string> };

export function ProviderForm({
  id,
  item,
  taken,
  onSubmit
}: {
  id: string;
  item: DNSProvider | null;
  taken: string[];
  onSubmit: (payload: ProviderRequest) => void;
}) {
  const [name, setName] = useState(item?.name ?? "");
  const [type, setType] = useState<DNSProviderType>(item?.type ?? "cloudflare");
  const [active, setActive] = useState(item?.is_active ?? true);
  const [config, setConfig] = useState<Record<string, string>>({});
  const [replacing, setReplacing] = useState(false);
  const [checked, setChecked] = useState(false);

  const editing = !item || replacing || type !== item.type;
  const errors = editing ? credentialErrors(type, config) : {};
  const nameError =
    name.trim().length < 2 ? "At least 2 characters" : taken.includes(name.trim()) ? "This name is already used" : null;

  const submit = () => {
    if (nameError || Object.keys(errors).length > 0) {
      setChecked(true);
      return;
    }
    onSubmit({ name: name.trim(), type, is_active: active, ...(editing ? { config: credentials(type, config) } : {}) });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <Select
        label="Provider"
        value={type}
        onChange={(value) => setType(value as DNSProviderType)}
        options={Object.entries(providerTypes).map(([value, { label }]) => ({ value, label }))}
      />
      <TextField label="Name" value={name} onChange={setName} error={checked && nameError} />
      {editing ? (
        providerTypes[type].fields.map((field) => {
          const Input = field.secret ? PasswordField : TextField;
          return (
            <Input
              key={field.key}
              label={field.label}
              hint={field.hint}
              value={config[field.key] ?? ""}
              onChange={(value) => setConfig((current) => ({ ...current, [field.key]: value }))}
              error={checked && errors[field.key]}
              autoComplete="off"
              spellCheck={false}
            />
          );
        })
      ) : (
        <div>
          <Button onClick={() => setReplacing(true)}>Replace credentials</Button>
        </div>
      )}
      {item ? <Switch label="Active" checked={active} onChange={setActive} /> : null}
    </Form>
  );
}
