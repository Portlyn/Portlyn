"use client";

import { useEffect, useState } from "react";

import { ProviderIcon } from "@/components/auth/provider-buttons";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Notice } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { type Column, DataTable } from "@/components/ui/table";
import { toast } from "@/components/ui/toast";
import { apiFetch } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import { type Connection, tripResult, visitProvider } from "@/lib/sign-in-providers";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";

const URL = "/api/v1/me/connections";
const PAGE = "/security";

export function ConnectionsPanel() {
  const { data: items, reload } = useResource(() => apiFetch<Connection[]>(URL), "The sign-in providers could not be loaded.");
  const removal = useLayer<Connection>();
  const { busy, run } = useAction();
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const result = tripResult(PAGE);
    if (result?.connected) toast.success(`${result.provider} connected`);
    if (result?.error) setError(result.error);
  }, []);

  const connect = (item: Connection) =>
    run(
      () =>
        visitProvider(() => apiFetch(`${URL}/${item.id}`, { method: "POST" }), { back: PAGE, provider: item.name, providerId: item.id }),
      `${item.name} could not be opened.`
    );
  const disconnect = async () => {
    if (await run(() => apiFetch(`${URL}/${removal.item?.id}`, { method: "DELETE" }), "The provider could not be disconnected.")) {
      removal.close();
      await reload();
    }
  };

  const columns: Column<Connection>[] = [
    {
      key: "used",
      label: "Last used",
      width: "minmax(130px, 1fr)",
      show: "tablet",
      render: (item) => (item.connected ? formatDateTime(item.last_used_at) : "")
    },
    {
      key: "change",
      label: "",
      width: "120px",
      align: "end",
      render: (item) =>
        item.connected ? (
          <Button onClick={() => removal.show(item)}>Disconnect</Button>
        ) : (
          <Button disabled={busy} onClick={() => void connect(item)}>
            Connect
          </Button>
        )
    }
  ];

  if (!items?.length) {
    return null;
  }
  return (
    <Panel>
      <PanelHead title="Single sign-on" />
      {error ? <Notice>{error}</Notice> : null}
      <DataTable
        items={items}
        rowKey={(item) => item.id}
        main={(item) => ({
          title: item.name,
          sub: item.connected ? item.email || "Connected" : "Not connected",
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
        title={`Disconnect ${removal.item?.name}?`}
        confirmLabel="Disconnect"
        busy={busy}
      >
        <p>You can no longer sign in with it, and groups that it gave you are gone.</p>
      </ConfirmDialog>
    </Panel>
  );
}
