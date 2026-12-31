"use client";

import { IconPencil, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { GroupForm, type GroupPayload } from "@/components/groups/group-form";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import type { MenuEntry } from "@/components/ui/menu";
import { apiFetch } from "@/lib/api";
import type { Group } from "@/lib/types";
import { useAction } from "@/lib/use-action";

const FORM = "group-form";

/** Create, edit and delete, for the list and the detail page. */
export function useGroupActions({ reload, onDeleted }: { reload: () => Promise<void>; onDeleted?: () => void }) {
  const [form, setForm] = useState<{ open: boolean; group: Group | null; key: number }>({ open: false, group: null, key: 0 });
  const [deleting, setDeleting] = useState<{ open: boolean; group?: Group }>({ open: false });
  const { busy, run } = useAction();
  const close = () => setForm({ ...form, open: false });

  const save = async (payload: GroupPayload) => {
    const done = await run(
      () =>
        apiFetch(form.group ? `/api/v1/groups/${form.group.id}` : "/api/v1/groups", {
          method: form.group ? "PATCH" : "POST",
          body: JSON.stringify(payload)
        }),
      "The group could not be saved."
    );
    if (done) {
      close();
      await reload();
    }
  };

  const remove = async () => {
    const id = deleting.group?.id;
    if (!(await run(() => apiFetch(`/api/v1/groups/${id}`, { method: "DELETE" }), "The group could not be deleted."))) return;
    setDeleting({ ...deleting, open: false });
    if (onDeleted) {
      onDeleted();
    } else {
      await reload();
    }
  };

  const openForm = (group: Group | null) => setForm((last) => ({ open: true, group, key: last.key + 1 }));

  const entries = (group: Group): MenuEntry[] => [
    { label: "Edit", icon: <IconPencil />, onSelect: () => openForm(group) },
    "line",
    {
      label: "Delete",
      icon: <IconTrash />,
      danger: true,
      disabled: group.is_system_group,
      onSelect: () => setDeleting({ open: true, group })
    }
  ];

  const layers = (
    <>
      <Drawer
        open={form.open}
        onClose={close}
        title={form.group ? form.group.name : "New group"}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={close} submitLabel={form.group ? "Save" : "Create"} />}
        source={{ section: "groups", id: form.group?.id }}
      >
        <GroupForm key={form.key} id={FORM} group={form.group} onSubmit={(payload) => void save(payload)} />
      </Drawer>
      <ConfirmDialog
        open={deleting.open}
        onClose={() => setDeleting({ ...deleting, open: false })}
        onConfirm={() => void remove()}
        title={`Delete ${deleting.group?.name}?`}
        busy={busy}
      >
        <p>Its members lose access to services that are open to this group only.</p>
      </ConfirmDialog>
    </>
  );

  return { entries, openForm, layers };
}
