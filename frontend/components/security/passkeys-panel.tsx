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
import { useSpeech } from "@/lib/language";
import type { UserCredential } from "@/lib/types";
import { useAction } from "@/lib/use-action";

const FORM = "passkey-form";

export function PasskeysPanel({ items, error, reload }: { items: UserCredential[] | null; error: string | null; reload: () => Promise<void> }) {
  const config = useAuthConfig();
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<UserCredential | null>(null);
  const [name, setName] = useState("");
  const { busy, error: refused, setError, run } = useSubmit();
  const removal = useAction();
  const { t, date } = useSpeech();
  const nameOf = (item: UserCredential) => item.label || t("passkey.unnamed");
  const columns: Column<UserCredential>[] = [
    {
      key: "used",
      label: t("passkey.lastUsed"),
      width: "minmax(130px, 1fr)",
      show: "all",
      render: (item) => date(item.last_used_at, t("passkey.never"))
    }
  ];

  const show = () => {
    setName("");
    setError(null);
    setAdding(true);
  };
  const add = async () => {
    if (await run("add", () => registerPasskey(name), t("passkey.addFailed"))) {
      setAdding(false);
      toast.success(t("passkey.added"));
      await reload();
    }
  };
  const remove = async () => {
    if (!removing) return;
    const done = await removal.run(
      () => apiFetch(`/api/v1/me/passkeys/${removing.id}`, { method: "DELETE" }),
      t("passkey.removeFailed")
    );
    if (done) {
      setRemoving(null);
      await reload();
    }
  };

  return (
    <Panel>
      <PanelHead title={t("passkey.title")}>
        {config?.passkeys_here ? <Button onClick={show}>{t("passkey.add")}</Button> : null}
      </PanelHead>
      {error ? <LoadError message={error} onRetry={() => void reload()} /> : null}
      {items ? (
        <DataTable
          items={items}
          rowKey={(item) => item.id}
          main={(item) => ({
            title: nameOf(item),
            sub: t(item.user_verified ? "passkey.addedOn" : "passkey.addedOnUnverified", { date: date(item.created_at, "") }),
            icon: (
              <IconTile>
                <IconFingerprint />
              </IconTile>
            )
          })}
          columns={columns}
          actions={(item) => (
            <RowMenu
              label={t("passkey.actions", { name: nameOf(item) })}
              entries={[{ label: t("action.remove"), icon: <IconTrash />, danger: true, onSelect: () => setRemoving(item) }]}
            />
          )}
          empty={t("passkey.empty")}
        />
      ) : error ? null : (
        <LoadingRows rows={1} />
      )}

      <Drawer
        open={adding}
        onClose={() => setAdding(false)}
        title={t("passkey.add")}
        footer={<DrawerButtons form={FORM} busy={busy !== null} onCancel={() => setAdding(false)} submitLabel={t("action.add")} />}
      >
        <Form id={FORM} onSubmit={() => void add()}>
          {refused ? <Notice>{refused}</Notice> : null}
          <TextField label={t("field.name")} placeholder="MacBook" value={name} onChange={setName} />
        </Form>
      </Drawer>

      <ConfirmDialog
        open={removing !== null}
        onClose={() => setRemoving(null)}
        onConfirm={() => void remove()}
        title={removing ? t("passkey.confirmRemove", { name: nameOf(removing) }) : ""}
        confirmLabel={t("action.remove")}
        busy={removal.busy}
      />
    </Panel>
  );
}
