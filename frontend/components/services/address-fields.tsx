"use client";

import { useState } from "react";

import { FieldRow, TextField } from "@/components/ui/field";
import { More } from "@/components/ui/more";
import { Select, TagsField } from "@/components/ui/select";
import type { TagParseResult } from "@/lib/access-rules";
import { buildServiceHostname } from "@/lib/service-host";
import type { Domain } from "@/lib/types";

export interface AddressDraft {
  name: string;
  subdomain: string;
  domainID: string | null;
  path: string;
  loginHosts: string[];
}

export function addressProblem(draft: AddressDraft) {
  return {
    name: draft.name.trim().length < 2 ? "At least 2 characters" : undefined,
    domain: draft.domainID ? undefined : "Choose a domain"
  };
}

function parseLabel(raw: string): TagParseResult {
  const value = raw.trim().toLowerCase();
  return /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(value) ? { value } : { error: `${raw.trim()} is not a single subdomain` };
}

export function AddressFields({
  draft,
  onChange,
  domains,
  checked,
  noPath
}: {
  draft: AddressDraft;
  onChange: (next: Partial<AddressDraft>) => void;
  domains: Domain[];
  checked: boolean;
  noPath?: boolean;
}) {
  const problems = addressProblem(draft);
  const [pathOpen] = useState(draft.path.trim().length > 1);
  const domain = domains.find((item) => String(item.id) === draft.domainID);
  const host = buildServiceHostname(domain?.name, draft.subdomain);
  return (
    <>
      <TextField label="Name" value={draft.name} onChange={(name) => onChange({ name })} error={checked && problems.name} />
      <FieldRow>
        <TextField
          label="Subdomain"
          placeholder="media"
          value={draft.subdomain}
          onChange={(subdomain) => onChange({ subdomain })}
          autoCapitalize="none"
          spellCheck={false}
        />
        <Select
          label="Domain"
          value={draft.domainID}
          onChange={(domainID) => onChange({ domainID })}
          options={domains.map((item) => ({ value: String(item.id), label: item.name }))}
          error={checked && problems.domain}
        />
      </FieldRow>
      {noPath ? null : (
        <More open={pathOpen}>
          <TextField
            label="Path"
            value={draft.path}
            onChange={(path) => onChange({ path })}
            placeholder="/"
            hint={host ? `${host}${draft.path.trim() === "/" ? "" : draft.path.trim()}` : undefined}
            autoCapitalize="none"
            spellCheck={false}
          />
        </More>
      )}
      {draft.subdomain.trim().startsWith("*") ? (
        <TagsField
          label="Subdomains that may ask for a login"
          placeholder="None"
          values={draft.loginHosts}
          onChange={(loginHosts) => onChange({ loginHosts })}
          parse={parseLabel}
        />
      ) : null}
    </>
  );
}
