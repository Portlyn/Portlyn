"use client";

import { IconPlus, IconX } from "@tabler/icons-react";

import { FieldGroup } from "@/components/settings/area-panel";
import type { DraftProblems, ProviderDraft } from "@/components/sign-in-providers/provider-draft";
import styles from "@/components/sign-in-providers/sign-in-providers.module.css";
import { Button } from "@/components/ui/button";
import { TextField } from "@/components/ui/field";
import { MultiSelect, Select, TagsField } from "@/components/ui/select";
import type { Group } from "@/lib/types";

/** Offers what a test brought back. Before the first one the values have to be typed. */
function ValuesField({ label, values, known, onChange }: { label: string; values: string[]; known: string[]; onChange: (values: string[]) => void }) {
  if (known.length > 0) {
    const options = [...new Set([...known, ...values])].map((value) => ({ value, label: value }));
    return <MultiSelect label={label} placeholder="None" options={options} values={values} onChange={onChange} />;
  }
  return <TagsField label={label} placeholder="None" values={values} onChange={onChange} parse={(raw) => ({ value: raw.trim() })} />;
}

export function GroupFields({
  draft,
  onChange,
  groups,
  seen,
  problems
}: {
  draft: ProviderDraft;
  onChange: (next: Partial<ProviderDraft>) => void;
  groups: Group[];
  seen: Record<string, string[]>;
  problems: DraftProblems;
}) {
  const claims = Object.keys(seen);
  const known = seen[draft.claim] ?? [];
  const setRow = (index: number, next: Partial<ProviderDraft["groups"][number]>) =>
    onChange({ groups: draft.groups.map((row, at) => (at === index ? { ...row, ...next } : row)) });

  return (
    <FieldGroup title="Groups">
      {draft.kind === "github" ? null : claims.length > 0 ? (
        <Select
          label="Taken from"
          value={draft.claim || null}
          onChange={(claim) => onChange({ claim: claim ?? "" })}
          options={[...new Set([...claims, draft.claim].filter(Boolean))].map((claim) => ({ value: claim, label: claim }))}
          error={problems.claim}
        />
      ) : (
        <TextField
          label="Claim with the groups"
          value={draft.claim}
          onChange={(claim) => onChange({ claim })}
          error={problems.claim}
          autoComplete="off"
          spellCheck={false}
        />
      )}
      <ValuesField label="Makes an admin" values={draft.admins} known={known} onChange={(admins) => onChange({ admins })} />
      {draft.groups.map((row, index) => (
        <div key={index} className={styles.mapping}>
          <Select
            label="Group here"
            value={row.groupId}
            onChange={(groupId) => setRow(index, { groupId })}
            options={groups.map((group) => ({ value: String(group.id), label: group.name }))}
          />
          <ValuesField label="At the provider" values={row.values} known={known} onChange={(values) => setRow(index, { values })} />
          <Button
            iconOnly
            variant="quiet"
            aria-label="Remove this group"
            onClick={() => onChange({ groups: draft.groups.filter((_, at) => at !== index) })}
          >
            <IconX />
          </Button>
        </div>
      ))}
      {problems.groups ? <span role="alert">{problems.groups}</span> : null}
      {groups.length > 0 ? (
        <div>
          <Button onClick={() => onChange({ groups: [...draft.groups, { groupId: null, values: [] }] })}>
            <IconPlus />
            Add a group
          </Button>
        </div>
      ) : null}
    </FieldGroup>
  );
}
