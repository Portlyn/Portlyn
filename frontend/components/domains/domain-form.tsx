"use client";

import { useState } from "react";

import { NetworkFields } from "@/components/access/network-fields";
import { Form, Segments, Switch, TextArea, TextField } from "@/components/ui/field";
import { Select } from "@/components/ui/select";
import type { DNSProvider, Domain, DomainPayload } from "@/lib/types";

export type DomainRequest = DomainPayload & { dns_provider_id?: number };

const HOSTNAME = /^(?=.{1,253}$)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$/i;

function hostnameError(name: string, taken: string[]) {
  if (name.startsWith("*")) return "Enter the domain without *. and add a wildcard certificate for it";
  if (!HOSTNAME.test(name)) return "A name such as example.com";
  return taken.includes(name.toLowerCase()) ? "This domain already exists" : null;
}

export function DomainForm({
  id,
  item,
  taken,
  providers,
  onSubmit
}: {
  id: string;
  item: Domain | null;
  taken: string[];
  providers: DNSProvider[];
  onSubmit: (payload: DomainRequest) => void;
}) {
  const active = providers.filter((provider) => provider.is_active);
  const [draft, setDraft] = useState<DomainPayload>(() => ({
    name: item?.name ?? "",
    type: item?.type === "subdomain" ? "subdomain" : "root",
    provider: item?.provider ?? "",
    notes: item?.notes ?? "",
    ip_allowlist: item?.ip_allowlist ?? [],
    ip_blocklist: item?.ip_blocklist ?? [],
    www_redirect: item?.www_redirect ?? ""
  }));
  const [certificate, setCertificate] = useState(active.length > 0);
  const [providerID, setProviderID] = useState<string | null>(null);
  const [checked, setChecked] = useState(false);
  const update = (next: Partial<DomainPayload>) => setDraft((current) => ({ ...current, ...next }));

  const name = draft.name.trim();
  const errors = {
    name: hostnameError(name, taken),
    provider: !item && certificate && active.length > 1 && !providerID ? "Choose a DNS provider" : null
  };

  const submit = () => {
    if (errors.name || errors.provider) {
      setChecked(true);
      return;
    }
    onSubmit({
      ...draft,
      name,
      ...(item ? {} : { auto_certificate: certificate, ...(certificate && providerID ? { dns_provider_id: Number(providerID) } : {}) })
    });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField
        label="Domain"
        placeholder="example.com"
        value={draft.name}
        onChange={(next) => update({ name: next })}
        error={checked && errors.name}
        autoCapitalize="none"
        autoComplete="off"
        spellCheck={false}
      />
      <Segments
        label="Type"
        value={draft.type}
        onChange={(type) => update({ type })}
        options={[
          { value: "root", label: "Main domain" },
          { value: "subdomain", label: "Subdomain" }
        ]}
      />
      {errors.name || name.toLowerCase().startsWith("www.") ? null : (
        <Select
          label="With and without www"
          value={draft.www_redirect || null}
          clearLabel="No redirect"
          options={[
            { value: "to_bare", label: `www.${name} leads to ${name}` },
            { value: "to_www", label: `${name} leads to www.${name}` }
          ]}
          onChange={(www_redirect) => update({ www_redirect: (www_redirect ?? "") as DomainPayload["www_redirect"] })}
        />
      )}
      {item ? null : (
        <Switch
          label="Request a certificate"
          hint={active.length === 0 ? "Needs an active DNS provider" : undefined}
          checked={certificate}
          onChange={setCertificate}
          disabled={active.length === 0}
        />
      )}
      {!item && certificate && active.length > 1 ? (
        <Select
          label="DNS provider"
          value={providerID}
          onChange={setProviderID}
          options={active.map((provider) => ({ value: String(provider.id), label: provider.name }))}
          error={checked && errors.provider}
        />
      ) : null}
      <NetworkFields
        allowed={draft.ip_allowlist}
        blocked={draft.ip_blocklist}
        onAllowed={(ip_allowlist) => update({ ip_allowlist })}
        onBlocked={(ip_blocklist) => update({ ip_blocklist })}
      />
      <TextField label="Provider" value={draft.provider} onChange={(provider) => update({ provider })} maxLength={255} />
      <TextArea label="Notes" rows={3} value={draft.notes} onChange={(notes) => update({ notes })} />
    </Form>
  );
}
