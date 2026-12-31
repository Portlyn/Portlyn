"use client";

import { IconDownload, IconShieldCheck, IconTrash } from "@tabler/icons-react";

import type { PemPayload } from "@/components/certificates/pem";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { RowMenu } from "@/components/ui/menu";
import { Panel, PanelHead } from "@/components/ui/panel";
import { DataTable } from "@/components/ui/table";
import { apiFetch, saveFile } from "@/lib/api";
import { formatRelative } from "@/lib/format";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { AuthorityForm } from "./authority-form";
import { AUTHORITIES, type Authority } from "./device-certificates";

const FORM = "authority-form";

export function AuthoritiesPanel({ items, onChanged }: { items: Authority[]; onChanged: () => Promise<unknown> }) {
  const form = useLayer<never>();
  const removal = useLayer<Authority>();
  const { busy, run } = useAction();

  const add = async (payload: PemPayload) => {
    if (await run(() => apiFetch(AUTHORITIES, { method: "POST", body: JSON.stringify(payload) }), "The authority could not be added.")) {
      form.close();
      await onChanged();
    }
  };

  const remove = async () => {
    if (await run(() => apiFetch(`${AUTHORITIES}/${removal.item?.id}`, { method: "DELETE" }), "The authority could not be removed.")) {
      removal.close();
      await onChanged();
    }
  };

  return (
    <Panel>
      <PanelHead title="Authorities">
        <Button onClick={() => form.show(null)}>Use your own</Button>
      </PanelHead>
      <DataTable
        section="client_authorities"
        items={items}
        rowKey={(item) => item.id}
        main={(item) => ({
          title: item.name,
          sub: item.uploaded ? (item.can_sign ? "Uploaded with its key" : "Uploaded") : "Made by Portlyn",
          icon: (
            <IconTile>
              <IconShieldCheck />
            </IconTile>
          )
        })}
        columns={[
          {
            key: "expires",
            label: "Expires",
            width: "minmax(120px, 1fr)",
            render: (item) => <span className="muted">{formatRelative(item.expires_at)}</span>
          }
        ]}
        actions={(item) => (
          <RowMenu
            label={`Actions for ${item.name}`}
            entries={[
              {
                label: "Download certificate",
                icon: <IconDownload />,
                onSelect: () => saveFile(`${item.name}.pem`, new Blob([item.certificate_pem], { type: "application/x-pem-file" }))
              },
              { label: "Remove", icon: <IconTrash />, danger: true, onSelect: () => removal.show(item) }
            ]}
          />
        )}
        empty="Portlyn makes one with the first certificate."
      />

      <Drawer
        open={form.open}
        onClose={form.close}
        title="Use your own authority"
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel="Add" />}
      >
        <AuthorityForm id={FORM} onSubmit={(payload) => void add(payload)} />
      </Drawer>
      <ConfirmDialog
        open={removal.open}
        onClose={removal.close}
        onConfirm={() => void remove()}
        title={`Remove ${removal.item?.name}?`}
        confirmLabel="Remove"
        busy={busy}
      >
        <p>All certificates it signed stop working at once.</p>
      </ConfirmDialog>
    </Panel>
  );
}
