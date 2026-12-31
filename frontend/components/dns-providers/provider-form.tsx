"use client";

import { useState } from "react";

import { ProviderFields } from "@/components/dns-providers/provider-fields";
import { credentialErrors, credentials, freeName } from "@/components/dns-providers/providers";
import { Button } from "@/components/ui/button";
import { Form, Switch, TextField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { Select } from "@/components/ui/select";
import type { DNSProvider, DNSProviderKind, DNSProviderPayload } from "@/lib/types";

export function ProviderForm({
  id,
  item,
  kinds,
  initialType,
  taken,
  onSubmit
}: {
  id: string;
  item: DNSProvider | null;
  kinds: DNSProviderKind[];
  initialType?: string;
  taken: string[];
  onSubmit: (payload: DNSProviderPayload) => void;
}) {
  const [name, setName] = useState(item?.name ?? "");
  const [type, setType] = useState(item?.type ?? initialType ?? null);
  const [active, setActive] = useState(item?.is_active ?? true);
  const [config, setConfig] = useState<Record<string, string>>({});
  const failed = item !== null && (item.last_test_status === "failed" || item.last_test_status === "unreachable");
  const [replacing, setReplacing] = useState(item?.last_test_status === "failed");
  const [checked, setChecked] = useState(false);

  const kind = kinds.find((entry) => entry.type === type);
  const editing = !item || replacing || type !== item.type;
  const errors = editing && kind ? credentialErrors(kind, config) : {};
  const nameError = taken.includes(name.trim()) ? "This name is already used" : null;

  const submit = () => {
    if (!kind || nameError || Object.keys(errors).length > 0) {
      setChecked(true);
      return;
    }
    onSubmit({
      name: name.trim() || freeName(kind.label, taken),
      type: kind.type,
      is_active: active,
      ...(editing ? { config: credentials(kind, config) } : {})
    });
  };

  return (
    <Form id={id} onSubmit={submit}>
      {failed ? <Notice>{item.last_test_error}</Notice> : null}
      <Select
        label="Provider"
        value={type}
        onChange={(value) => {
          setType(value);
          setConfig({});
        }}
        options={kinds.map((entry) => ({ value: entry.type, label: entry.label }))}
        error={checked && !kind && "Choose your provider"}
      />
      {kind && editing ? <ProviderFields kind={kind} config={config} onChange={setConfig} errors={checked ? errors : {}} /> : null}
      {kind && !editing ? (
        <div>
          <Button onClick={() => setReplacing(true)}>Replace credentials</Button>
        </div>
      ) : null}
      <TextField
        label="Name"
        placeholder={kind ? freeName(kind.label, taken) : undefined}
        value={name}
        onChange={setName}
        maxLength={255}
        error={checked && nameError}
      />
      {item ? <Switch label="Active" checked={active} onChange={setActive} /> : null}
    </Form>
  );
}
