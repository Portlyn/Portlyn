"use client";

import { IconSend, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { RowMenu } from "@/components/ui/menu";
import { Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { InviteForm, type InvitePayload } from "@/components/users/invite-form";
import { InviteLink } from "@/components/users/invite-link";
import { apiFetch } from "@/lib/api";
import { formatDateTime, formatRelative } from "@/lib/format";
import { type Invitation, type InvitationLink, invitationName } from "@/lib/people";
import { fileOf, useSetupFile } from "@/lib/setup-file";
import type { Group, Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";

const FORM = "invite-form";

const expired = (invitation: Invitation) => Date.parse(invitation.expires_at) <= Date.now();

const columns: Column<Invitation>[] = [
  { key: "role", label: "Role", width: "minmax(0, 0.6fr)", show: "tablet", render: (item) => (item.role === "admin" ? "Admin" : "Viewer") },
  {
    key: "end",
    label: "Ends",
    width: "minmax(110px, 0.9fr)",
    render: (item) =>
      expired(item) ? <Status tone="off">Expired</Status> : <span title={formatDateTime(item.expires_at)}>{formatRelative(item.expires_at)}</span>
  }
];

/** Inviting people, and the list of those who have not come in yet. */
export function useInvitations() {
  const { data, reload } = useResource(() => apiFetch<Invitation[]>("/api/v1/invitations"), "Invitations could not be loaded.");
  const [choices, setChoices] = useState<{ groups: Group[]; services: Service[]; key: number }>({ groups: [], services: [], key: 0 });
  const form = useLayer<true>();
  const link = useLayer<InvitationLink>();
  const withdraw = useLayer<Invitation>();
  const setup = useSetupFile();
  const { busy, run } = useAction();

  const invite = () =>
    void run(async () => {
      const [groups, services] = await Promise.all([apiFetch<Group[]>("/api/v1/groups"), apiFetch<Service[]>("/api/v1/services")]);
      setChoices((last) => ({ groups, services, key: last.key + 1 }));
      form.show(true);
    }, "Groups and services could not be loaded.");

  const send = async (payload: InvitePayload) => {
    const done = await run(async () => {
      link.show(await apiFetch<InvitationLink>("/api/v1/invitations", { method: "POST", body: JSON.stringify(payload) }));
    }, "The invitation could not be created.");
    if (done) {
      form.close();
      await reload();
    }
  };

  const sendAgain = async (invitation: Invitation) => {
    const done = await run(async () => {
      link.show(await apiFetch<InvitationLink>(`/api/v1/invitations/${invitation.id}/renew`, { method: "POST" }));
    }, "The invitation could not be sent again.");
    if (done) await reload();
  };

  const confirmWithdraw = async () => {
    if (await run(() => apiFetch(`/api/v1/invitations/${withdraw.item?.id}`, { method: "DELETE" }), "The invitation could not be withdrawn.")) {
      withdraw.close();
      await reload();
    }
  };

  const panel =
    data && data.length > 0 ? (
      <Panel>
        <PanelHead title="Invitations" />
        <DataTable
          items={data}
          rowKey={(invitation) => invitation.id}
          main={(invitation) => ({ title: invitationName(invitation), sub: invitation.name ? invitation.email : undefined })}
          columns={columns}
          actions={(invitation) => (
            <RowMenu
              label={`Actions for the invitation of ${invitationName(invitation)}`}
              entries={[
                { label: "Send again", icon: <IconSend />, onSelect: () => void sendAgain(invitation) },
                "line",
                { label: "Withdraw", icon: <IconTrash />, danger: true, onSelect: () => withdraw.show(invitation) }
              ]}
            />
          )}
          empty=""
        />
      </Panel>
    ) : null;

  const layers = (
    <>
      <Drawer
        open={form.open}
        onClose={form.close}
        title="Invite somebody"
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel="Invite" />}
      >
        <InviteForm
          key={choices.key}
          id={FORM}
          groups={choices.groups.filter((group) => !fileOf(setup, "groups", group.id))}
          services={choices.services.filter((service) => !fileOf(setup, "services", service.id))}
          onSubmit={(payload) => void send(payload)}
        />
      </Drawer>
      <InviteLink open={link.open} invitation={link.item} onClose={link.close} />
      <ConfirmDialog
        open={withdraw.open}
        onClose={withdraw.close}
        onConfirm={() => void confirmWithdraw()}
        title={withdraw.item ? `Withdraw the invitation for ${invitationName(withdraw.item)}?` : ""}
        confirmLabel="Withdraw"
        busy={busy}
      >
        <p>The link stops working.</p>
      </ConfirmDialog>
    </>
  );

  return { invite, panel, layers };
}
