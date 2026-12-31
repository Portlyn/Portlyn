"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import { LoadingRows } from "@/components/ui/empty";
import { SearchInput } from "@/components/ui/field";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelFilters, PanelHead } from "@/components/ui/panel";
import { Select } from "@/components/ui/select";
import { type Column, DataTable } from "@/components/ui/table";
import { useInvitations } from "@/components/users/use-invitations";
import { useUserActions } from "@/components/users/use-user-actions";
import { UserStatus } from "@/components/users/user-status";
import { displayName, roleLabel, signInLabel } from "@/components/users/users";
import { apiFetch } from "@/lib/api";
import { formatDateTime, formatRelative } from "@/lib/format";
import type { User } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

const filters: Record<string, { label: string; matches: (user: User) => boolean }> = {
  admin: { label: "Admins", matches: (user) => user.role === "admin" },
  viewer: { label: "Viewers", matches: (user) => user.role === "viewer" },
  active: { label: "Active", matches: (user) => user.active },
  inactive: { label: "Deactivated", matches: (user) => !user.active && !user.awaiting_approval },
  waiting: { label: "Waiting for approval", matches: (user) => Boolean(user.awaiting_approval) }
};

const columns: Column<User>[] = [
  { key: "role", label: "Role", width: "minmax(0, 0.6fr)", show: "tablet", render: roleLabel },
  { key: "signin", label: "Signs in with", width: "minmax(0, 1fr)", show: "desktop", render: signInLabel },
  {
    key: "login",
    label: "Last login",
    width: "minmax(0, 0.8fr)",
    show: "tablet",
    render: (user) => <span title={formatDateTime(user.last_login_at)}>{formatRelative(user.last_login_at)}</span>
  },
  {
    key: "status",
    label: "Status",
    width: "minmax(110px, 0.7fr)",
    render: (user) => <UserStatus user={user} />
  }
];

export default function UsersPage() {
  const { data: users, error, reload } = useResource(() => apiFetch<User[]>("/api/v1/users"), "Users could not be loaded.");
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<string | null>(null);
  const actions = useUserActions({ reload });
  const invitations = useInvitations();

  const wanted = query.trim().toLowerCase();
  const found = users?.filter(
    (user) =>
      (!filter || filters[filter].matches(user)) &&
      [user.email, user.display_name, user.username].some((value) => value.toLowerCase().includes(wanted))
  );

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Users">
          <PanelFilters>
            <SearchInput value={query} onChange={setQuery} label="Search users" />
            <Select
              bare
              label="Filter"
              clearLabel="All users"
              value={filter}
              onChange={setFilter}
              options={Object.entries(filters).map(([value, { label }]) => ({ value, label }))}
            />
          </PanelFilters>
          <Button onClick={() => actions.openForm(null)}>New user</Button>
          <Button variant="primary" onClick={invitations.invite}>
            Invite
          </Button>
        </PanelHead>
        {found ? (
          <DataTable
            section="users"
            items={found}
            rowKey={(user) => user.id}
            main={(user) => ({
              title: (
                <>
                  {displayName(user)}
                  {actions.own(user) ? <span className="muted"> (you)</span> : null}
                </>
              ),
              sub: user.display_name ? user.email : user.username,
              href: `/users/detail?id=${user.id}`
            })}
            columns={columns}
            actions={(user) => <RowMenu label={`Actions for ${displayName(user)}`} entries={actions.entries(user)} />}
            empty="No user matches."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>
      {invitations.panel}
      {actions.layers}
      {invitations.layers}
    </PageStack>
  );
}
