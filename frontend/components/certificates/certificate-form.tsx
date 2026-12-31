"use client";

import { useState } from "react";

import { certificateTitle, otherNames } from "@/components/certificates/certificate-state";
import { Form, Switch } from "@/components/ui/field";
import { More } from "@/components/ui/more";
import { Select, TagsField } from "@/components/ui/select";
import type { TagParseResult } from "@/lib/access-rules";
import type { Certificate, CertificatePayload, DNSProvider } from "@/lib/types";

const NAME = /^(\*\.)?([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/i;

function parseName(raw: string): TagParseResult {
  const value = raw.trim().toLowerCase();
  return NAME.test(value) ? { value } : { error: `${raw.trim()} is not a domain name` };
}

const HTTP = "http";

export function CertificateForm({
  id,
  item,
  providers,
  onSubmit
}: {
  id: string;
  item: Certificate | null;
  providers: DNSProvider[];
  onSubmit: (payload: CertificatePayload) => void;
}) {
  const [names, setNames] = useState(item ? [certificateTitle(item), ...otherNames(item)] : []);
  const [validation, setValidation] = useState<string | null>(
    item ? (item.challenge_type === "dns-01" ? String(item.dns_provider_id) : HTTP) : null
  );
  const [issuer, setIssuer] = useState<CertificatePayload["issuer"]>(item?.issuer ?? "letsencrypt_prod");
  const [renew, setRenew] = useState(item?.is_auto_renew ?? true);
  const [checked, setChecked] = useState(false);
  const usable = providers.filter((provider) => provider.is_active || String(provider.id) === validation);

  const submit = () => {
    if (names.length === 0) {
      setChecked(true);
      return;
    }
    onSubmit({
      names,
      issuer,
      is_auto_renew: renew,
      ...(validation === HTTP ? { challenge_type: "http-01" } : validation ? { challenge_type: "dns-01", dns_provider_id: Number(validation) } : {})
    });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TagsField
        label="Names"
        placeholder="photos.example.com or *.example.com"
        values={names}
        onChange={setNames}
        parse={parseName}
        error={checked && names.length === 0 && "Enter at least one name"}
      />
      <More open={item !== null}>
        <Select
          label="Validation"
          value={validation}
          onChange={setValidation}
          clearLabel={item ? undefined : "Automatic"}
          options={[
            { value: HTTP, label: "Over HTTP, port 80" },
            ...usable.map((provider) => ({ value: String(provider.id), label: `Over DNS, ${provider.name}` }))
          ]}
        />
        <Select
          label="Issuer"
          hint={issuer === "letsencrypt_staging" ? "For testing, browsers do not trust these certificates" : undefined}
          value={issuer}
          onChange={(value) => setIssuer(value as CertificatePayload["issuer"])}
          options={[
            { value: "letsencrypt_prod", label: "Let's Encrypt" },
            { value: "letsencrypt_staging", label: "Let's Encrypt staging" }
          ]}
        />
        <Switch label="Renew automatically" checked={renew} onChange={setRenew} />
      </More>
    </Form>
  );
}
