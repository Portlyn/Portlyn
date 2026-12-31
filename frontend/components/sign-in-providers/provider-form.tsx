"use client";

import { useState } from "react";

import { FieldGroup } from "@/components/settings/area-panel";
import { GroupFields } from "@/components/sign-in-providers/group-fields";
import { cleanAddress, presets } from "@/components/sign-in-providers/presets";
import { draftFrom, draftProblems, newDraft, payloadOf, type ProviderDraft, switchKind } from "@/components/sign-in-providers/provider-draft";
import { ExternalButton } from "@/components/ui/button";
import { Choices, Field, FieldRow, Form, PasswordField, Switch, TextField } from "@/components/ui/field";
import { Notice, CopyLine } from "@/components/ui/notice";
import { Select, TagsField } from "@/components/ui/select";
import type { TagParseResult } from "@/lib/access-rules";
import type { Newcomers, ProviderKind, SignInProvider, SignInProviderPayload } from "@/lib/sign-in-providers";
import type { Group } from "@/lib/types";

function parseDomain(raw: string): TagParseResult {
  const value = raw.trim().replace(/^@/, "").toLowerCase();
  return /^([a-z0-9-]+\.)+[a-z0-9-]{2,}$/.test(value) ? { value } : { error: `${raw} is not a domain` };
}

const everybody: Partial<Record<ProviderKind, string>> = {
  google: "Anyone with a Google account",
  github: "Anyone with a GitHub account"
};

export function ProviderForm({
  id,
  item,
  groups,
  taken,
  redirectURL,
  error,
  onSubmit
}: {
  id: string;
  item: SignInProvider | null;
  groups: Group[];
  taken: string[];
  redirectURL: string;
  error: string | null;
  onSubmit: (payload: SignInProviderPayload) => void;
}) {
  const [draft, setDraft] = useState<ProviderDraft>(() => (item ? draftFrom(item) : newDraft("google")));
  const [checked, setChecked] = useState(false);
  const preset = presets[draft.kind];
  const problems = draftProblems(draft, item, taken);
  const shown: typeof problems = checked ? problems : {};
  const change = (next: Partial<ProviderDraft>) => setDraft((current) => ({ ...current, ...next }));
  const page = preset.page(cleanAddress(draft.address), draft.part.trim());

  const submit = () => {
    if (Object.keys(problems).length > 0) {
      setChecked(true);
    } else {
      onSubmit(payloadOf(draft, item?.enabled ?? true));
    }
  };

  return (
    <Form id={id} onSubmit={submit}>
      {error ? (
        <div ref={(node) => node?.scrollIntoView?.({ block: "center" })}>
          <Notice>{error}</Notice>
        </div>
      ) : null}
      <Select
        label="Provider"
        value={draft.kind}
        onChange={(kind) => setDraft((current) => switchKind(current, kind as ProviderKind))}
        options={Object.entries(presets).map(([value, { label }]) => ({ value, label }))}
      />
      <TextField label="Name" value={draft.name} onChange={(name) => change({ name })} maxLength={64} error={shown.name} />
      {preset.address ? (
        <TextField
          label={preset.address.label}
          placeholder={preset.address.placeholder}
          value={draft.address}
          onChange={(address) => change({ address })}
          error={shown.address}
          autoComplete="off"
          spellCheck={false}
        />
      ) : null}
      {preset.part ? (
        <TextField
          label={preset.part.label}
          placeholder={preset.part.placeholder}
          value={draft.part}
          onChange={(part) => change({ part })}
          error={shown.part}
          autoComplete="off"
          spellCheck={false}
        />
      ) : null}
      {preset.own ? <Switch label="Is in my own network" checked={draft.own} onChange={(own) => change({ own })} /> : null}
      <Field label="Redirect address" hint="Enter it at the provider">
        {() => <CopyLine value={redirectURL} label="Copy the redirect address" />}
      </Field>
      {page && !page.startsWith("/") ? (
        <div>
          <ExternalButton href={page} target="_blank" rel="noreferrer">
            Open {preset.label}
          </ExternalButton>
        </div>
      ) : null}
      <FieldRow>
        <TextField
          label="Client ID"
          value={draft.clientId}
          onChange={(clientId) => change({ clientId })}
          error={shown.clientId}
          autoComplete="off"
          spellCheck={false}
        />
        <PasswordField
          label="Client secret"
          placeholder={item?.client_secret_configured ? "Unchanged" : ""}
          value={draft.clientSecret}
          onChange={(clientSecret) => change({ clientSecret })}
          error={shown.clientSecret}
          autoComplete="new-password"
        />
      </FieldRow>

      <FieldGroup title="People">
        <Choices<Newcomers>
          label="Who gets an account"
          value={draft.newcomers}
          onChange={(newcomers) => change({ newcomers })}
          options={[
            { value: "nobody", label: "Nobody new" },
            { value: "domains", label: "People with certain email addresses" },
            { value: "everybody", label: everybody[draft.kind] ?? "Everybody the provider lets in" }
          ]}
        />
        {draft.newcomers === "domains" ? (
          <TagsField
            label="Email domains"
            placeholder="example.com"
            values={draft.domains}
            onChange={(domains) => change({ domains })}
            parse={parseDomain}
          />
        ) : null}
        {shown.domains ? <span role="alert">{shown.domains}</span> : null}
        {draft.newcomers !== "nobody" ? (
          <Switch label="Approve new accounts first" checked={draft.approve} onChange={(approve) => change({ approve })} />
        ) : null}
        {draft.kind !== "microsoft" ? (
          <Switch
            label="Connect to existing accounts with the same email"
            checked={draft.linkByEmail}
            onChange={(linkByEmail) => change({ linkByEmail })}
          />
        ) : null}
        {preset.verified === undefined ? (
          <Switch
            label="Only accept confirmed email addresses"
            checked={draft.verified}
            onChange={(verified) => change({ verified })}
          />
        ) : null}
      </FieldGroup>

      {item && preset.claim ? <GroupFields draft={draft} onChange={change} groups={groups} seen={item.seen_values} problems={shown} /> : null}
    </Form>
  );
}
