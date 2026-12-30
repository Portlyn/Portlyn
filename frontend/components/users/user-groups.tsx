"use client";

import { LoadingRows } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import type { Group } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

/** The API only lists members per group, so every group with members is asked once. */
async function loadGroupsOf(userID: number) {
  const groups = await apiFetch<Group[]>("/api/v1/groups");
  const details = await Promise.all(
    groups.filter((group) => group.member_count).map((group) => apiFetch<Group>(`/api/v1/groups/${group.id}`))
  );
  return details.filter((group) => group.members?.some((member) => member.id === userID));
}

export function UserGroups({ userID }: { userID: number }) {
  const { data: groups, error, reload } = useResource(() => loadGroupsOf(userID), "Groups could not be loaded.");
  return (
    <Panel>
      <PanelHead title="Groups" />
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {groups ? (
        <DataTable
          items={groups}
          rowKey={(group) => group.id}
          main={(group) => ({ title: group.name, sub: group.description, href: `/groups/detail?id=${group.id}` })}
          columns={[]}
          empty="Not in any group."
        />
      ) : error ? null : (
        <LoadingRows rows={1} />
      )}
    </Panel>
  );
}
