"use client";

import { useGroupActions } from "@/components/groups/use-group-actions";
import { Button } from "@/components/ui/button";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import type { Group } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

export default function GroupsPage() {
  const { data: groups, error, reload } = useResource(() => apiFetch<Group[]>("/api/v1/groups"), "Groups could not be loaded.");
  const actions = useGroupActions({ reload });

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Groups">
          <Button variant="primary" onClick={() => actions.openForm(null)}>
            New group
          </Button>
        </PanelHead>
        {groups ? (
          <DataTable
            section="groups"
            items={groups}
            rowKey={(group) => group.id}
            main={(group) => ({
              title: group.name,
              sub: `${group.member_count ?? 0} ${group.member_count === 1 ? "member" : "members"}`,
              href: `/groups/detail?id=${group.id}`
            })}
            columns={[
              {
                key: "description",
                label: "Description",
                width: "minmax(0, 2.5fr)",
                show: "tablet",
                render: (group) => <span className="muted">{group.description}</span>
              }
            ]}
            actions={(group) => <RowMenu label={`Actions for ${group.name}`} entries={actions.entries(group)} />}
            empty="Groups open a service to some users and not to others."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>
      {actions.layers}
    </PageStack>
  );
}
