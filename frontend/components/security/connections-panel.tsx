"use client";

import { useEffect, useState } from "react";

import { ssoMessage } from "@/components/auth/messages";
import { ProviderIcon } from "@/components/auth/provider-buttons";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Notice } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { type Column, DataTable } from "@/components/ui/table";
import { toast } from "@/components/ui/toast";
import { ApiError, apiFetch } from "@/lib/api";
import { useSpeech } from "@/lib/language";
import { type Connection, tripResult, visitProvider } from "@/lib/sign-in-providers";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";

const URL = "/api/v1/me/connections";
const PAGE = "/security";

export function ConnectionsPanel() {
  const { t, date } = useSpeech();
  const { data: items, reload } = useResource(() => apiFetch<Connection[]>(URL), t("connection.loadFailed"));
  const removal = useLayer<Connection>();
  const { busy, run } = useAction();
  const [connected, setConnected] = useState<string | null>(null);
  const [error, setError] = useState<ApiError | null>(null);

  useEffect(() => {
    const result = tripResult(PAGE);
    if (result?.connected) setConnected(result.provider);
    if (result?.error) setError(new ApiError(result.error.message, 0, result.error.code));
  }, []);
  useEffect(() => {
    if (!connected) return;
    toast.success(t("connection.done", { provider: connected }));
    setConnected(null);
  }, [connected, t]);

  const connect = (item: Connection) =>
    run(
      () =>
        visitProvider(() => apiFetch(`${URL}/${item.id}`, { method: "POST" }), { back: PAGE, provider: item.name, providerId: item.id }),
      t("connection.openFailed", { provider: item.name })
    );
  const disconnect = async () => {
    if (await run(() => apiFetch(`${URL}/${removal.item?.id}`, { method: "DELETE" }), t("connection.failed"))) {
      removal.close();
      await reload();
    }
  };

  const columns: Column<Connection>[] = [
    {
      key: "used",
      label: t("passkey.lastUsed"),
      width: "minmax(130px, 1fr)",
      show: "tablet",
      render: (item) => (item.connected ? date(item.last_used_at, t("passkey.never")) : "")
    },
    {
      key: "change",
      label: "",
      width: "120px",
      align: "end",
      render: (item) =>
        item.connected ? (
          <Button onClick={() => removal.show(item)}>{t("connection.disconnect")}</Button>
        ) : (
          <Button disabled={busy} onClick={() => void connect(item)}>
            {t("connection.connect")}
          </Button>
        )
    }
  ];

  if (!items?.length) {
    return null;
  }
  return (
    <Panel>
      <PanelHead title={t("connection.title")} />
      {error ? <Notice>{ssoMessage(error)}</Notice> : null}
      <DataTable
        items={items}
        rowKey={(item) => item.id}
        main={(item) => ({
          title: item.name,
          sub: item.connected ? item.email || t("connection.connected") : t("connection.none"),
          icon: (
            <IconTile>
              <ProviderIcon kind={item.kind} />
            </IconTile>
          )
        })}
        columns={columns}
        empty=""
      />
      <ConfirmDialog
        open={removal.open}
        onClose={removal.close}
        onConfirm={() => void disconnect()}
        title={t("connection.confirm", { provider: removal.item?.name ?? "" })}
        confirmLabel={t("connection.disconnect")}
        busy={busy}
      >
        <p>{t("connection.confirmText")}</p>
      </ConfirmDialog>
    </Panel>
  );
}
