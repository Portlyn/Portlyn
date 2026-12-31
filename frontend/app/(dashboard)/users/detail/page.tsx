"use client";

import { useRouter, useSearchParams } from "next/navigation";
import { Suspense } from "react";

import { Crumbs } from "@/components/shell/crumbs";
import { Button } from "@/components/ui/button";
import { LoadingPage } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { Columns, Facts, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { useUserActions } from "@/components/users/use-user-actions";
import { UserGroups } from "@/components/users/user-groups";
import { UserServices } from "@/components/users/user-services";
import { UserSessions } from "@/components/users/user-sessions";
import { displayName, roleLabel, signInLabel } from "@/components/users/users";
import { apiFetch } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import type { SessionInfo, User } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

function UserDetail({ id }: { id: number }) {
  const router = useRouter();
  const { data, error, reload } = useResource(
    () => Promise.all([apiFetch<User>(`/api/v1/users/${id}`), apiFetch<SessionInfo[]>(`/api/v1/users/${id}/sessions`)]),
    "The user could not be loaded."
  );
  const actions = useUserActions({ reload, onDeleted: () => router.replace("/users") });

  if (!data) {
    return error ? (
      <>
        <Crumbs href="/users" label="Users">
          Not available
        </Crumbs>
        <LoadError message={error} onRetry={reload} />
      </>
    ) : (
      <LoadingPage />
    );
  }

  const [user, sessions] = data;
  const name = displayName(user);
  return (
    <>
      <Crumbs href="/users" label="Users">
        {name}
      </Crumbs>
      <Columns
        aside={
          <Panel>
            <PanelHead title="Account" />
            <Facts
              narrow
              items={[
                [
                  "Status",
                  <Status key="status" tone={user.active ? "ok" : "off"}>
                    {user.active ? "Active" : "Deactivated"}
                  </Status>
                ],
                ["Email", user.email],
                user.username !== "" && ["Username", user.username],
                ["Role", roleLabel(user)],
                ["Signs in with", signInLabel(user)],
                ["Second factor", user.mfa_enabled ? "On" : "Off"],
                user.must_change_password && ["Password", "Has to be changed at the next login"],
                ["Last login", formatDateTime(user.last_login_at)],
                ["Created", formatDateTime(user.created_at)]
              ]}
            />
          </Panel>
        }
      >
        {error ? <LoadError message={error} onRetry={reload} /> : null}
        <Panel>
          <PanelHead title={name} note={actions.own(user) ? "you" : undefined}>
            <Button onClick={() => actions.openForm(user)}>Edit</Button>
            <RowMenu label={`Actions for ${name}`} entries={actions.entries(user).slice(1)} />
          </PanelHead>
        </Panel>
        <UserServices user={user} />
        <UserSessions userID={user.id} own={actions.own(user)} sessions={sessions} reload={reload} />
        <UserGroups userID={user.id} />
      </Columns>
      {actions.layers}
    </>
  );
}

function FromAddress() {
  const id = Number(useSearchParams().get("id"));
  return <UserDetail key={id} id={id} />;
}

export default function UserDetailPage() {
  return (
    <Suspense fallback={<LoadingPage />}>
      <FromAddress />
    </Suspense>
  );
}
