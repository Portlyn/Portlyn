"use client";

import { Choices, Switch, TextField } from "@/components/ui/field";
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
  { value: "members", label: "Only some groups" },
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
  accountOnly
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
}) {
  const offered = accountOnly ? options.filter(({ value }) => value === "account" || value === "members") : options;
  return (
    <>
      <Choices<Who>
        label="Who gets in"
        value={draft.who}
        onChange={(who) => onChange({ who })}
        options={inheritLabel ? [{ value: "inherit", label: inheritLabel }, ...offered] : offered}
      />
      {draft.who === "members" || draft.who === "certificate" ? (
        <MultiSelect
          label="Groups"
          placeholder={draft.who === "members" ? "Choose" : "Every certificate"}
          options={[
            { value: "role:admin", label: "Admins" },
            { value: "role:viewer", label: "Viewers" },
            ...groups.map((group) => ({ value: `group:${group.id}`, label: group.name }))
          ]}
          values={draft.members}
          onChange={(members) => onChange({ members })}
          error={errors.members}
        />
      ) : null}
      {draft.who === "account" || draft.who === "members" ? (
        <Switch label="Only through single sign-on" checked={draft.sso} onChange={(sso) => onChange({ sso })} />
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
        <Select
          label="Device certificate"
          clearLabel="Not asked for"
          placeholder="Not asked for"
          options={accountOnly ? certificateOptions.filter(({ value }) => value === "required") : certificateOptions}
          value={draft.certificate || null}
          onChange={(value) => onChange({ certificate: (value ?? "") as AccessDraft["certificate"] })}
        />
      ) : null}
    </>
  );
}
