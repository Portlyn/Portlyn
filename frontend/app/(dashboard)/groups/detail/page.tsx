"use client";

import { useRouter, useSearchParams } from "next/navigation";
import { Suspense } from "react";

import { Members } from "@/components/groups/members";
import { useGroupActions } from "@/components/groups/use-group-actions";
import { Crumbs } from "@/components/shell/crumbs";
import { Button, LinkButton } from "@/components/ui/button";
import { LoadingPage } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { Columns, Facts, Panel, PanelHead } from "@/components/ui/panel";
import { apiFetch } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import type { Group, Service, User } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

function GroupDetail({ id }: { id: number }) {
  const router = useRouter();
  const { data, error, reload } = useResource(
    () => Promise.all([apiFetch<Group>(`/api/v1/groups/${id}`), apiFetch<User[]>("/api/v1/users")]),
    "The group could not be loaded."
  );
  const services = useResource(() => apiFetch<Service[]>("/api/v1/services"), "Could not be loaded");
  const actions = useGroupActions({ reload, onDeleted: () => router.replace("/groups") });

  if (!data) {
    return error ? (
      <>
        <Crumbs href="/groups" label="Groups">
          Not available
        </Crumbs>
        <LoadError message={error} onRetry={reload} />
      </>
    ) : (
      <LoadingPage />
    );
  }

  const [group, users] = data;
  const opened = services.data?.filter((service) => service.allowed_groups?.includes(group.id));
  return (
    <>
      <Crumbs href="/groups" label="Groups">
        {group.name}
      </Crumbs>
      <Columns
        aside={
          <Panel>
            <PanelHead title="Group" />
            <Facts
              narrow
              items={[
                group.description !== "" && ["Description", group.description],
                [
                  "Opens",
                  opened
                    ? opened.length > 0
                      ? opened.map((service) => (
                          <div key={service.id}>
                            <LinkButton variant="link" href={`/services/detail?id=${service.id}`}>
                              {service.name}
                            </LinkButton>
                          </div>
                        ))
                      : "No services"
                    : (services.error ?? "Loading")
                ],
                group.is_system_group && ["Type", "Built in"],
                ["Created", formatDateTime(group.created_at)]
              ]}
            />
          </Panel>
        }
      >
        {error ? <LoadError message={error} onRetry={reload} /> : null}
        <Panel>
          <PanelHead title={group.name}>
            <Button onClick={() => actions.openForm(group)}>Edit</Button>
            <RowMenu label={`Actions for ${group.name}`} entries={actions.entries(group).slice(2)} />
          </PanelHead>
        </Panel>
        <Members group={group} users={users} reload={reload} />
      </Columns>
      {actions.layers}
    </>
  );
}

function FromAddress() {
  const id = Number(useSearchParams().get("id"));
  return <GroupDetail key={id} id={id} />;
}

export default function GroupDetailPage() {
  return (
    <Suspense fallback={<LoadingPage />}>
      <FromAddress />
    </Suspense>
  );
}
