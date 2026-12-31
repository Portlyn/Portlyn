"use client";

import { IconPencil, IconShieldOff, IconTrash, IconUserCheck, IconUserOff } from "@tabler/icons-react";
import { useState } from "react";

import { useAuth } from "@/components/providers";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import type { MenuEntry } from "@/components/ui/menu";
import { UserForm } from "@/components/users/user-form";
import { displayName } from "@/components/users/users";
import { apiFetch } from "@/lib/api";
import type { User, UserPayload } from "@/lib/types";
import { useAction } from "@/lib/use-action";

const FORM = "user-form";

type Confirmed = "deactivate" | "reset" | "delete";

const questions: Record<Confirmed, { title: (name: string) => string; text: string; button: string }> = {
  deactivate: { title: (name) => `Deactivate ${name}?`, text: "All sessions, open connections, API tokens and invitations of this user end.", button: "Deactivate" },
  reset: {
    title: (name) => `Reset the second factor of ${name}?`,
    text: "The authenticator app and the recovery codes stop working, and all sessions end.",
    button: "Reset"
  },
  delete: { title: (name) => `Delete ${name}?`, text: "The account goes with its access, sessions, API tokens and invitations.", button: "Delete" }
};

/** What an admin can do with an account, for the list and the detail page. */
export function useUserActions({ reload, onDeleted }: { reload: () => Promise<void>; onDeleted?: () => void }) {
  const { user: current } = useAuth();
  const [form, setForm] = useState<{ open: boolean; user: User | null; key: number }>({ open: false, user: null, key: 0 });
  const [confirm, setConfirm] = useState<{ open: boolean; action: Confirmed; user?: User }>({ open: false, action: "delete" });
  const { busy, run } = useAction();
  const question = questions[confirm.action];
  const own = (user?: User | null) => user !== undefined && user !== null && user.id === current?.id;

  const patch = (user: User, payload: Partial<UserPayload>) =>
    run(() => apiFetch(`/api/v1/users/${user.id}`, { method: "PATCH", body: JSON.stringify(payload) }), "The user could not be saved.");

  /** The hub creates every account as active, a deactivated one takes a second request. */
  const create = (payload: Partial<UserPayload>) =>
    run(async () => {
      const user = await apiFetch<User>("/api/v1/users", { method: "POST", body: JSON.stringify(payload) });
      if (user.active !== payload.active) {
        await apiFetch(`/api/v1/users/${user.id}`, { method: "PATCH", body: JSON.stringify({ active: payload.active }) });
      }
    }, "The user could not be created.");

  const save = async (payload: Partial<UserPayload>) => {
    const done = form.user ? await patch(form.user, payload) : await create(payload);
    if (done) {
      setForm({ ...form, open: false });
      await reload();
    }
  };

  const activate = async (user: User) => {
    if (await patch(user, { active: true })) {
      await reload();
    }
  };

  const confirmed = async () => {
    const { action, user } = confirm;
    if (!user) return;
    const path = `/api/v1/users/${user.id}`;
    const done =
      action === "deactivate"
        ? await patch(user, { active: false })
        : action === "reset"
          ? await run(() => apiFetch(`${path}/mfa/reset`, { method: "POST" }), "The second factor could not be reset.")
          : await run(() => apiFetch(path, { method: "DELETE" }), "The user could not be deleted.");
    if (!done) return;
    setConfirm({ ...confirm, open: false });
    if (action === "delete" && onDeleted) {
      onDeleted();
    } else {
      await reload();
    }
  };

  const openForm = (user: User | null) => setForm((last) => ({ open: true, user, key: last.key + 1 }));
  const ask = (action: Confirmed, user: User) => setConfirm({ open: true, action, user });

  const entries = (user: User): MenuEntry[] => [
    { label: "Edit", icon: <IconPencil />, onSelect: () => openForm(user) },
    { label: "Reset second factor", icon: <IconShieldOff />, disabled: !user.mfa_enabled, onSelect: () => ask("reset", user) },
    user.active
      ? { label: "Deactivate", icon: <IconUserOff />, disabled: own(user), onSelect: () => ask("deactivate", user) }
      : { label: user.awaiting_approval ? "Approve" : "Activate", icon: <IconUserCheck />, onSelect: () => void activate(user) },
    "line",
    { label: "Delete", icon: <IconTrash />, danger: true, disabled: own(user), onSelect: () => ask("delete", user) }
  ];

  const layers = (
    <>
      <Drawer
        open={form.open}
        onClose={() => setForm({ ...form, open: false })}
        title={form.user ? displayName(form.user) : "New user"}
        footer={
          <DrawerButtons
            form={FORM}
            busy={busy}
            onCancel={() => setForm({ ...form, open: false })}
            submitLabel={form.user ? "Save" : "Create"}
          />
        }
      >
        <UserForm key={form.key} id={FORM} user={form.user} own={own(form.user)} onSubmit={(payload) => void save(payload)} />
      </Drawer>
      <ConfirmDialog
        open={confirm.open}
        onClose={() => setConfirm({ ...confirm, open: false })}
        onConfirm={() => void confirmed()}
        title={confirm.user ? question.title(displayName(confirm.user)) : ""}
        confirmLabel={question.button}
        busy={busy}
      >
        <p>
          {question.text}
          {own(confirm.user) ? " You are signed out here as well." : null}
        </p>
      </ConfirmDialog>
    </>
  );

  return { entries, openForm, own, layers };
}
