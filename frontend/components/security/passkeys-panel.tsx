"use client";

import { IconFingerprint, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { registerPasskey } from "@/components/auth/passkeys";
import { useAuthConfig } from "@/components/auth/use-auth-config";
import { useSubmit } from "@/components/auth/use-submit";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { Form, TextField } from "@/components/ui/field";
import { RowMenu } from "@/components/ui/menu";
import { LoadError, Notice } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { type Column, DataTable } from "@/components/ui/table";
import { toast } from "@/components/ui/toast";
import { apiFetch } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import type { UserCredential } from "@/lib/types";
import { useAction } from "@/lib/use-action";

const FORM = "passkey-form";

const columns: Column<UserCredential>[] = [
  {
    key: "used",
    label: "Last used",
    width: "minmax(130px, 1fr)",
    show: "all",
    render: (item) => formatDateTime(item.last_used_at)
  }
];

const nameOf = (item: UserCredential) => item.label || "Unnamed passkey";

export function PasskeysPanel({ items, error, reload }: { items: UserCredential[] | null; error: string | null; reload: () => Promise<void> }) {
  const config = useAuthConfig();
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<UserCredential | null>(null);
  const [name, setName] = useState("");
  const { busy, error: refused, setError, run } = useSubmit();
  const removal = useAction();

  const show = () => {
    setName("");
    setError(null);
    setAdding(true);
  };
  const add = async () => {
    if (await run("add", () => registerPasskey(name), "The passkey could not be added.")) {
      setAdding(false);
      toast.success("Passkey added");
      await reload();
    }
  };
  const remove = async () => {
    if (!removing) return;
    const done = await removal.run(
      () => apiFetch(`/api/v1/me/passkeys/${removing.id}`, { method: "DELETE" }),
      "The passkey could not be removed."
    );
    if (done) {
      setRemoving(null);
      await reload();
    }
  };

  return (
    <Panel>
      <PanelHead title="Passkeys">
        {config?.passkeys_here ? <Button onClick={show}>Add passkey</Button> : null}
      </PanelHead>
      {error ? <LoadError message={error} onRetry={() => void reload()} /> : null}
      {items ? (
        <DataTable
          items={items}
          rowKey={(item) => item.id}
          main={(item) => ({
            title: nameOf(item),
            sub: `Added ${formatDateTime(item.created_at)}${item.user_verified ? "" : ", without PIN or fingerprint"}`,
            icon: (
              <IconTile>
                <IconFingerprint />
              </IconTile>
            )
          })}
          columns={columns}
          actions={(item) => (
            <RowMenu
              label={`Actions for ${nameOf(item)}`}
              entries={[{ label: "Remove", icon: <IconTrash />, danger: true, onSelect: () => setRemoving(item) }]}
            />
          )}
          empty="Sign in with your fingerprint, face or a security key."
        />
      ) : error ? null : (
        <LoadingRows rows={1} />
      )}

      <Drawer
        open={adding}
        onClose={() => setAdding(false)}
        title="Add passkey"
        footer={<DrawerButtons form={FORM} busy={busy !== null} onCancel={() => setAdding(false)} submitLabel="Add" />}
      >
        <Form id={FORM} onSubmit={() => void add()}>
          {refused ? <Notice>{refused}</Notice> : null}
          <TextField label="Name" placeholder="MacBook" value={name} onChange={setName} />
        </Form>
      </Drawer>

      <ConfirmDialog
        open={removing !== null}
        onClose={() => setRemoving(null)}
        onConfirm={() => void remove()}
        title={removing ? `Remove ${nameOf(removing)}?` : ""}
        confirmLabel="Remove"
        busy={removal.busy}
      />
    </Panel>
  );
}
