"use client";

import { useState } from "react";

import { NetworkFields } from "@/components/access/network-fields";
import { nameState, rootOrSubdomain } from "@/components/domains/name-state";
import { useNameLookup } from "@/components/domains/use-name-lookup";
import { Form, Switch, TextArea, TextField } from "@/components/ui/field";
import { More } from "@/components/ui/more";
import { Select } from "@/components/ui/select";
import { Status } from "@/components/ui/status";
import type { DNSProvider, Domain, DomainPayload, WWWRedirect } from "@/lib/types";

const HOSTNAME = /^(?=.{1,253}$)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$/i;

export function hostnameError(name: string, taken: string[]) {
  if (name.startsWith("*")) return "Enter the domain without *.";
  if (!HOSTNAME.test(name)) return "A name such as example.com";
  return taken.includes(name.toLowerCase()) ? "This domain already exists" : null;
}

function LookupState({ name }: { name: string }) {
  const { lookup, busy } = useNameLookup(name.includes(".") && !hostnameError(name, []) ? name : null);
  if (!lookup) return busy ? <Status tone="wait">Checking</Status> : null;
  if (!lookup.public) return <Status tone="off">Only works in your network</Status>;
  const state = nameState(lookup.state, lookup.addresses);
  return <Status tone={state.tone === "bad" ? "warn" : state.tone}>{state.text}</Status>;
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
  onSubmit: (payload: DomainPayload) => void;
}) {
  const [draft, setDraft] = useState({
    name: item?.name ?? "",
    notes: item?.notes ?? "",
    ip_allowlist: item?.ip_allowlist ?? [],
    ip_blocklist: item?.ip_blocklist ?? [],
    www_redirect: item?.www_redirect ?? ("" as WWWRedirect)
  });
  const [providerID, setProviderID] = useState<string | null>(item?.dns_provider_id ? String(item.dns_provider_id) : null);
  const [certificate, setCertificate] = useState(true);
  const [checked, setChecked] = useState(false);
  const update = (next: Partial<typeof draft>) => setDraft((current) => ({ ...current, ...next }));

  const name = draft.name.trim().toLowerCase();
  const error = hostnameError(name, taken);
  const usable = providers.filter((provider) => provider.is_active || String(provider.id) === providerID);
  const limited = draft.ip_allowlist.length > 0 || draft.ip_blocklist.length > 0;

  const submit = () => {
    if (error) {
      setChecked(true);
      return;
    }
    onSubmit({
      ...draft,
      name,
      ...(item ? {} : { type: rootOrSubdomain(name), auto_certificate: certificate }),
      ...(providerID ? { dns_provider_id: Number(providerID) } : item?.dns_provider_id ? { dns_provider_id: 0 } : {})
    });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField
        label="Domain"
        placeholder="example.com"
        value={draft.name}
        onChange={(next) => update({ name: next })}
        hint={name === item?.name ? undefined : <LookupState name={name} />}
        error={checked && error}
        autoCapitalize="none"
        autoComplete="off"
        spellCheck={false}
      />
      {usable.length > 0 ? (
        <Select
          label="DNS provider"
          value={providerID}
          onChange={setProviderID}
          clearLabel="Automatic"
          options={usable.map((provider) => ({ value: String(provider.id), label: provider.name }))}
        />
      ) : null}
      <More open={limited || draft.notes !== "" || draft.www_redirect !== ""}>
        {error || name.startsWith("www.") ? null : (
          <Select
            label="With and without www"
            value={draft.www_redirect || null}
            clearLabel="No redirect"
            options={[
              { value: "to_bare", label: `www.${name} leads to ${name}` },
              { value: "to_www", label: `${name} leads to www.${name}` }
            ]}
            onChange={(next) => update({ www_redirect: (next ?? "") as WWWRedirect })}
          />
        )}
        <NetworkFields
          allowed={draft.ip_allowlist}
          blocked={draft.ip_blocklist}
          onAllowed={(ip_allowlist) => update({ ip_allowlist })}
          onBlocked={(ip_blocklist) => update({ ip_blocklist })}
        />
        <TextArea label="Notes" rows={3} value={draft.notes} onChange={(notes) => update({ notes })} />
        {item ? null : <Switch label="Request a certificate" checked={certificate} onChange={setCertificate} />}
      </More>
    </Form>
  );
}
