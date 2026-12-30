"use client";

import { IconUserMinus } from "@tabler/icons-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { Form } from "@/components/ui/field";
import { Panel, PanelHead } from "@/components/ui/panel";
import { MultiSelect } from "@/components/ui/select";
import { Status } from "@/components/ui/status";
import { DataTable } from "@/components/ui/table";
import { displayName, roleLabel } from "@/components/users/users";
import { apiFetch } from "@/lib/api";
import type { Group, User } from "@/lib/types";
import { useAction } from "@/lib/use-action";

const FORM = "members-form";

export function Members({ group, users, reload }: { group: Group; users: User[]; reload: () => Promise<void> }) {
  const [adding, setAdding] = useState(false);
  const [chosen, setChosen] = useState<string[]>([]);
  const [checked, setChecked] = useState(false);
  const [removing, setRemoving] = useState<{ open: boolean; user?: User }>({ open: false });
  const { busy, run } = useAction();

  const members = group.members ?? [];
  const others = users.filter((user) => !members.some((member) => member.id === user.id));
  const path = `/api/v1/groups/${group.id}/members`;

  const add = async () => {
    if (chosen.length === 0) {
      setChecked(true);
      return;
    }
    const done = await run(async () => {
      for (const id of chosen) {
        await apiFetch(path, { method: "POST", body: JSON.stringify({ user_id: Number(id) }) });
      }
    }, "The members could not be added.");
    if (done) {
      setAdding(false);
    }
    await reload();
  };

  const remove = async () => {
    const done = await run(
      () => apiFetch(`${path}/${removing.user?.id}`, { method: "DELETE" }),
      "The member could not be removed."
    );
    if (done) {
      setRemoving({ ...removing, open: false });
      await reload();
    }
  };

  return (
    <Panel>
      <PanelHead title="Members">
        <Button
          variant="primary"
          disabled={others.length === 0}
          onClick={() => {
            setChosen([]);
            setChecked(false);
            setAdding(true);
          }}
        >
          Add members
        </Button>
      </PanelHead>
      <DataTable
        items={members}
        rowKey={(user) => user.id}
        main={(user) => ({
          title: displayName(user),
          sub: user.display_name ? user.email : undefined,
          href: `/users/detail?id=${user.id}`
        })}
        columns={[
          { key: "role", label: "Role", width: "minmax(0, 0.7fr)", show: "tablet", render: roleLabel },
          {
            key: "status",
            label: "Status",
            width: "minmax(110px, 0.7fr)",
            render: (user) => <Status tone={user.active ? "ok" : "off"}>{user.active ? "Active" : "Deactivated"}</Status>
          }
        ]}
        actions={(user) => (
          <Button
            variant="quiet"
            iconOnly
            aria-label={`Remove ${displayName(user)}`}
            onClick={() => setRemoving({ open: true, user })}
          >
            <IconUserMinus />
          </Button>
        )}
        empty="Nobody is in this group."
      />

      <Drawer
        open={adding}
        onClose={() => setAdding(false)}
        title="Add members"
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={() => setAdding(false)} submitLabel="Add" />}
      >
        <Form id={FORM} onSubmit={() => void add()}>
          <MultiSelect
            label="Users"
            placeholder="Select users"
            options={others.map((user) => ({ value: String(user.id), label: user.display_name ? `${user.display_name}, ${user.email}` : user.email }))}
            values={chosen}
            onChange={setChosen}
            error={checked && chosen.length === 0 ? "At least one user" : null}
          />
        </Form>
      </Drawer>
      <ConfirmDialog
        open={removing.open}
        onClose={() => setRemoving({ ...removing, open: false })}
        onConfirm={() => void remove()}
        title={removing.user ? `Remove ${displayName(removing.user)} from ${group.name}?` : ""}
        confirmLabel="Remove"
        busy={busy}
      >
        <p>The user loses access to services that are open to this group only.</p>
      </ConfirmDialog>
    </Panel>
  );
}
