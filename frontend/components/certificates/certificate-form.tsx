"use client";

import { useState } from "react";

import { hasUnreadTags } from "@/components/domains/unread-tags";
import { Form, Segments, Switch, TextField } from "@/components/ui/field";
import { Select, TagsField } from "@/components/ui/select";
import type { TagParseResult } from "@/lib/access-rules";
import { hasDate } from "@/lib/format";
import type { Certificate, CertificatePayload, DNSProvider, Domain } from "@/lib/types";

const NAME = /^(\*\.)?([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/i;

function parseName(raw: string): TagParseResult {
  const value = raw.trim().toLowerCase();
  return NAME.test(value) ? { value } : { error: `${raw.trim()} is not a domain name` };
}

function draftFrom(item: Certificate | null, domains: Domain[]) {
  return {
    domainID: item?.domain_id ?? domains[0]?.id ?? 0,
    name: item?.primary_domain || item?.domain?.name || domains[0]?.name || "",
    type: item?.type ?? ("single" as CertificatePayload["type"]),
    others: item?.sans?.map((entry) => entry.domain_name) ?? [],
    challenge: item?.challenge_type ?? ("http-01" as CertificatePayload["challenge_type"]),
    providerID: item?.dns_provider_id ? String(item.dns_provider_id) : null,
    issuer: item?.issuer ?? ("letsencrypt_prod" as CertificatePayload["issuer"]),
    renew: item?.is_auto_renew ?? true,
    days: String(item?.renewal_window_days ?? 30),
    expires: hasDate(item?.expires_at) ? item.expires_at.slice(0, 10) : ""
  };
}

type Draft = ReturnType<typeof draftFrom>;

export function CertificateForm({
  id,
  item,
  domains,
  providers,
  onSubmit
}: {
  id: string;
  item: Certificate | null;
  domains: Domain[];
  providers: DNSProvider[];
  onSubmit: (payload: CertificatePayload) => void;
}) {
  const [initial] = useState(() => draftFrom(item, domains));
  const [draft, setDraft] = useState(initial);
  const [checked, setChecked] = useState(false);
  const update = (next: Partial<Draft>) => setDraft((current) => ({ ...current, ...next }));

  const wildcard = draft.type === "wildcard";
  const overDNS = draft.challenge === "dns-01";
  const usable = providers.filter((provider) => provider.is_active || String(provider.id) === draft.providerID);
  const providerID = draft.providerID ?? (usable.length === 1 ? String(usable[0].id) : null);
  const days = Number(draft.days);
  const errors = {
    name: !NAME.test(draft.name.trim())
      ? "A name such as example.com"
      : !wildcard && draft.name.trim().startsWith("*.")
        ? "Choose wildcard for a name with *."
        : null,
    provider: overDNS && !providerID ? (usable.length ? "Choose a DNS provider" : "Add a DNS provider first") : null,
    days: !draft.renew || (Number.isInteger(days) && days >= 7 && days <= 90) ? null : "Between 7 and 90 days"
  };

  const wildcardFor = (domainID: number): Partial<Draft> => {
    const base = domains.find((domain) => domain.id === domainID)?.name ?? "";
    return { name: `*.${base}`, others: [base], type: "wildcard", challenge: "dns-01" };
  };

  const changeDomain = (value: string | null) => {
    const domainID = Number(value);
    const name = domains.find((domain) => domain.id === domainID)?.name ?? "";
    update({ domainID, ...(wildcard ? wildcardFor(domainID) : { name }) });
  };

  const changeType = (type: Draft["type"]) => {
    if (type === draft.type) return;
    if (type === "wildcard") {
      update(wildcardFor(draft.domainID));
      return;
    }
    update({
      type,
      name: draft.name.replace(/^\*\./, ""),
      others: type === "single" || wildcard ? [] : draft.others
    });
  };

  const submit = () => {
    if (Object.values(errors).some(Boolean) || hasUnreadTags(id)) {
      setChecked(true);
      return;
    }
    onSubmit({
      domain_id: draft.domainID,
      primary_domain: draft.name.trim(),
      type: draft.type,
      challenge_type: draft.challenge,
      issuer: draft.issuer,
      sans: draft.others,
      renewal_window_days: draft.renew ? days : Number(initial.days),
      is_auto_renew: draft.renew,
      dns_provider_id: overDNS ? Number(providerID) : null,
      ...(draft.expires && draft.expires !== initial.expires ? { expires_at: new Date(draft.expires).toISOString() } : {})
    });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <Select
        label="Domain"
        value={draft.domainID ? String(draft.domainID) : null}
        onChange={changeDomain}
        options={domains.map((domain) => ({ value: String(domain.id), label: domain.name }))}
      />
      <Segments
        label="Covers"
        value={draft.type}
        onChange={changeType}
        options={[
          { value: "single", label: "One name" },
          { value: "multi_san", label: "Several" },
          { value: "wildcard", label: "Wildcard" }
        ]}
      />
      <TextField
        label="Name"
        value={draft.name}
        onChange={(name) => update({ name })}
        error={checked && errors.name}
        autoCapitalize="none"
        autoComplete="off"
        spellCheck={false}
      />
      {draft.type === "single" && draft.others.length === 0 ? null : (
        <TagsField
          label="More names"
          placeholder={wildcard ? "example.com" : "www.example.com"}
          hint={wildcard ? "The domain itself is only covered when it is listed here" : undefined}
          values={draft.others}
          onChange={(others) => update({ others })}
          parse={parseName}
        />
      )}
      {wildcard ? null : (
        <Segments
          label="Validation"
          value={draft.challenge}
          onChange={(challenge) => update({ challenge })}
          options={[
            { value: "http-01", label: "Validate over HTTP" },
            { value: "dns-01", label: "Validate over DNS" }
          ]}
        />
      )}
      {overDNS ? (
        <Select
          label="DNS provider"
          value={providerID}
          onChange={(next) => update({ providerID: next })}
          options={usable.map((provider) => ({ value: String(provider.id), label: provider.name }))}
          error={checked && errors.provider}
        />
      ) : null}
      <Select
        label="Issuer"
        hint={draft.issuer === "letsencrypt_staging" ? "For testing, browsers do not trust these certificates" : undefined}
        value={draft.issuer}
        onChange={(issuer) => update({ issuer: issuer as Draft["issuer"] })}
        options={[
          { value: "letsencrypt_prod", label: "Let's Encrypt" },
          { value: "letsencrypt_staging", label: "Let's Encrypt staging" }
        ]}
      />
      <Switch label="Renew automatically" checked={draft.renew} onChange={(renew) => update({ renew })} />
      {draft.renew ? (
        <TextField
          label="Renew this many days before expiry"
          type="number"
          min={7}
          max={90}
          value={draft.days}
          onChange={(value) => update({ days: value })}
          error={checked && errors.days}
        />
      ) : null}
      <TextField
        label="Expiry date"
        hint="Only for certificates that were issued elsewhere"
        type="date"
        value={draft.expires}
        onChange={(expires) => update({ expires })}
      />
    </Form>
  );
}
