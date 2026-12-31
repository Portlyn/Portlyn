"use client";

import { IconPencil, IconPlayerPause, IconPlayerPlay, IconTrash } from "@tabler/icons-react";

import { PortForm } from "@/components/ports/port-form";
import { AppIcon } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status, type Tone } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { formatBytes, formatPortRange, protocolLabel } from "@/lib/port-forwards";
import type { Node, PortForward, PortForwardPayload, PortForwardStatus } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";

const FORM = "port-form";

const states: Record<PortForwardStatus["state"], { tone: Tone; label: string }> = {
  listening: { tone: "ok", label: "Open" },
  pending: { tone: "wait", label: "Waiting for node" },
  error: { tone: "bad", label: "Error" },
  disabled: { tone: "off", label: "Paused" }
};

const columns: Column<PortForward>[] = [
  {
    key: "target",
    label: "Target",
    width: "minmax(0, 1.4fr)",
    show: "desktop",
    render: (item) => (
      <>
        {item.node_id ? item.node_name || `Node ${item.node_id}` : "This server"}
        <span className="muted">
          , {item.target_host}:{formatPortRange(item.target_port, item.port_count)}
        </span>
      </>
    )
  },
  {
    key: "traffic",
    label: "Connections",
    width: "150px",
    show: "tablet",
    render: (item) => (
      <>
        {item.status.active} open<span className="muted">, {formatBytes(item.status.rx_bytes + item.status.tx_bytes)}</span>
      </>
    )
  },
  {
    key: "status",
    label: "Status",
    width: "minmax(150px, 1fr)",
    render: (item) => (
      <Status tone={states[item.status.state].tone} title={item.status.error}>
        {item.status.error || states[item.status.state].label}
        {item.status.denied > 0 ? `, ${item.status.denied} refused` : ""}
      </Status>
    )
  }
];

export default function PortsPage() {
  const { data, error, reload } = useResource(
    () => Promise.all([apiFetch<PortForward[]>("/api/v1/port-forwards"), apiFetch<Node[]>("/api/v1/nodes")]),
    "Ports could not be loaded.",
    10_000
  );
  const form = useLayer<PortForward>();
  const removal = useLayer<PortForward>();
  const { busy, run } = useAction();
  const [items, nodes] = data ?? [null, []];

  const save = async (payload: PortForwardPayload) => {
    const saved = await run(
      () =>
        apiFetch(form.item ? `/api/v1/port-forwards/${form.item.id}` : "/api/v1/port-forwards", {
          method: form.item ? "PATCH" : "POST",
          body: JSON.stringify(payload)
        }),
      "The port could not be saved."
    );
    if (saved) {
      form.close();
      await reload();
    }
  };

  const toggle = async (item: PortForward) => {
    await run(
      () => apiFetch(`/api/v1/port-forwards/${item.id}`, { method: "PATCH", body: JSON.stringify({ enabled: !item.enabled }) }),
      "The port could not be changed."
    );
    await reload();
  };

  const remove = async () => {
    if (await run(() => apiFetch(`/api/v1/port-forwards/${removal.item?.id}`, { method: "DELETE" }), "The port could not be deleted.")) {
      removal.close();
      await reload();
    }
  };

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Ports">
          <Button variant="primary" onClick={() => form.show(null)}>
            New port
          </Button>
        </PanelHead>
        {items ? (
          <DataTable
            section="ports"
            items={items}
            rowKey={(item) => item.id}
            main={(item) => ({
              title: item.name,
              sub: `${formatPortRange(item.listen_port, item.port_count)} ${protocolLabel(item.protocol)}`,
              icon: <AppIcon hints={[item.name]} />,
              onClick: () => form.show(item)
            })}
            columns={columns}
            actions={(item) => (
              <RowMenu
                label={`Actions for ${item.name}`}
                entries={[
                  { label: "Edit", icon: <IconPencil />, onSelect: () => form.show(item) },
                  {
                    label: item.enabled ? "Pause" : "Resume",
                    icon: item.enabled ? <IconPlayerPause /> : <IconPlayerPlay />,
                    onSelect: () => void toggle(item)
                  },
                  "line",
                  { label: "Delete", icon: <IconTrash />, danger: true, onSelect: () => removal.show(item) }
                ]}
              />
            )}
            empty="Ports for game servers, SSH and everything else that is not a website."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>

      <Drawer
        open={form.open}
        onClose={form.close}
        title={form.item ? form.item.name : "New port"}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel={form.item ? "Save" : "Create"} />}
        source={{ section: "ports", id: form.item?.id }}
      >
        <PortForm key={form.item?.id ?? "new"} id={FORM} item={form.item} nodes={nodes} onSubmit={(payload) => void save(payload)} />
      </Drawer>

      <ConfirmDialog
        open={removal.open}
        onClose={removal.close}
        onConfirm={() => void remove()}
        title={`Delete ${removal.item?.name}?`}
        busy={busy}
      >
        <p>Open connections are dropped.</p>
      </ConfirmDialog>
    </PageStack>
  );
}
