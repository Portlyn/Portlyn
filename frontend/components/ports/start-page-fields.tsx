"use client";

import { usePeople } from "@/components/access/use-people";
import { Segments, Switch } from "@/components/ui/field";
import { MultiSelect } from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import type { StartPageDraft } from "@/lib/start-page";
import type { Group } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

function Members({ values, onChange, error }: { values: string[]; onChange: (members: string[]) => void; error?: string | false | null }) {
  const people = usePeople();
  const groups = useResource(() => apiFetch<Group[]>("/api/v1/groups"), "Groups could not be loaded.");
  return (
    <MultiSelect
      label="People and groups"
      placeholder="Choose"
      options={[
        ...(groups.data ?? []).map((group) => ({ value: `group:${group.id}`, label: group.name })),
        ...[...people].map(([id, name]) => ({ value: `user:${id}`, label: name }))
      ]}
      nameOf={(value) => value.replace("user:", "Person ").replace("group:", "Group ")}
      values={values}
      onChange={onChange}
      error={error || undefined}
    />
  );
}

export function StartPageFields({
  draft,
  onChange,
  error
}: {
  draft: StartPageDraft;
  onChange: (next: StartPageDraft) => void;
  error?: string | false | null;
}) {
  return (
    <>
      <Switch
        label="Show on the start page"
        checked={draft.mode !== ""}
        onChange={(on) => onChange({ ...draft, mode: on ? (draft.members.length > 0 ? "some" : "everyone") : "" })}
      />
      {draft.mode === "" ? null : (
        <Segments
          label="For"
          value={draft.mode}
          onChange={(mode) => onChange({ ...draft, mode })}
          options={[
            { value: "everyone", label: "Everyone" },
            { value: "some", label: "Some people" }
          ]}
        />
      )}
      {draft.mode === "some" ? <Members values={draft.members} onChange={(members) => onChange({ ...draft, members })} error={error} /> : null}
    </>
  );
}
