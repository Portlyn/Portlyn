"use client";

import { useState } from "react";

import { ProviderChoice } from "@/components/access/provider-choice";
import { usePeople } from "@/components/access/use-people";
import { Choices, Switch, TextField } from "@/components/ui/field";
import { More } from "@/components/ui/more";
import { MultiSelect, Select, TagsField } from "@/components/ui/select";
import type { TagParseResult } from "@/lib/access-rules";
import type { AccessDraft, Who } from "@/lib/service-access";
import type { Group } from "@/lib/types";

function parseMail(raw: string): TagParseResult {
  const value = raw.trim().toLowerCase().replace(/^@/, "");
  return /^([^\s@]+@)?[a-z0-9-]+(\.[a-z0-9-]+)+$/.test(value) ? { value } : { error: `${raw.trim()} is not an email address or domain` };
}

const options: Array<{ value: Who; label: string; hint?: string }> = [
  { value: "account", label: "Everyone with an account" },
  { value: "members", label: "Only some people or groups" },
  { value: "email", label: "People with a code by email" },
  { value: "pin", label: "People who know a PIN" },
  { value: "certificate", label: "Devices with a certificate" },
  { value: "public", label: "Anyone, without signing in" }
];

const certificateOptions = [
  { value: "required", label: "Needed as well" },
  { value: "accepted", label: "Replaces the sign-in" }
];

export function WhoFields({
  draft,
  onChange,
  groups,
  errors,
  pinExists,
  inheritLabel,
  accountOnly,
  inheritLimited
}: {
  draft: AccessDraft;
  onChange: (next: Partial<AccessDraft>) => void;
  groups: Group[];
  errors: Partial<Record<"members" | "pin" | "emails", string>>;
  pinExists?: boolean;
  /** Offers to take over the access of a service group. */
  inheritLabel?: string;
  /** SSH and VNC are never open to people without an account. */
  accountOnly?: boolean;
  /** The service group only lets some in, so naming more people makes a difference. */
  inheritLimited?: boolean;
}) {
  const offered = accountOnly ? options.filter(({ value }) => value === "account" || value === "members") : options;
  const people = usePeople();
  const [detailed] = useState(draft.sso || draft.certificate !== "");
  const isPerson = (entry: string) => entry.startsWith("user:");
  const named = draft.members.filter(isPerson);
  const personOptions = [...people].map(([id, name]) => ({ value: `user:${id}`, label: name }));
  const nameOf = (value: string) => (isPerson(value) ? `Person ${value.slice(5)}` : value);
  return (
    <>
      <Choices<Who>
        label="Who gets in"
        value={draft.who}
        onChange={(who) => onChange({ who })}
        options={inheritLabel ? [{ value: "inherit", label: inheritLabel }, ...offered] : offered}
      />
      {draft.who === "inherit" && (inheritLimited || named.length > 0) ? (
        <MultiSelect
          label="And these people"
          placeholder="Nobody else"
          options={personOptions}
          nameOf={nameOf}
          values={named}
          onChange={(next) => onChange({ members: [...draft.members.filter((entry) => !isPerson(entry)), ...next] })}
        />
      ) : null}
      {draft.who === "members" || draft.who === "certificate" ? (
        <MultiSelect
          label="People and groups"
          placeholder={draft.who === "members" ? "Choose" : "Every certificate"}
          options={[
            { value: "role:admin", label: "Admins" },
            { value: "role:viewer", label: "Viewers" },
            ...groups.map((group) => ({ value: `group:${group.id}`, label: group.name })),
            ...personOptions
          ]}
          nameOf={nameOf}
          values={draft.members}
          onChange={(members) => onChange({ members })}
          error={errors.members}
        />
      ) : null}
      {draft.who === "email" ? (
        <TagsField
          label="Allowed addresses"
          placeholder="Anyone, or lena@example.com, or example.com"
          values={draft.emails}
          onChange={(emails) => onChange({ emails })}
          parse={parseMail}
        />
      ) : null}
      {errors.emails ? <span role="alert">{errors.emails}</span> : null}
      {draft.who === "pin" ? (
        <TextField
          label="PIN"
          placeholder={pinExists ? "Unchanged" : ""}
          value={draft.pin}
          onChange={(pin) => onChange({ pin })}
          error={errors.pin}
          autoComplete="off"
        />
      ) : null}
      {draft.who === "pin" || draft.who === "email" ? (
        <TextField label="Hint for visitors" placeholder="None" value={draft.hint} onChange={(hint) => onChange({ hint })} />
      ) : null}
      {["account", "members", "email", "pin"].includes(draft.who) ? (
        <More label="Sign-in" open={detailed}>
          {draft.who === "account" || draft.who === "members" ? (
            <>
              <Switch label="Only through single sign-on" checked={draft.sso} onChange={(sso) => onChange({ sso })} />
              {draft.sso ? <ProviderChoice values={draft.providers} onChange={(providers) => onChange({ providers })} /> : null}
            </>
          ) : null}
          <Select
            label="Device certificate"
            clearLabel="Not asked for"
            placeholder="Not asked for"
            options={accountOnly ? certificateOptions.filter(({ value }) => value === "required") : certificateOptions}
            value={draft.certificate || null}
            onChange={(value) => onChange({ certificate: (value ?? "") as AccessDraft["certificate"] })}
          />
        </More>
      ) : null}
    </>
  );
}
