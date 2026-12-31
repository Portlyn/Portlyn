"use client";

import { IconDeviceMobile, IconPencil, IconRefresh, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { ConfigDialog, type DeviceConfig } from "@/components/devices/config-dialog";
import { DeviceDrawer } from "@/components/devices/device-drawer";
import { DeviceForm, type DevicePayload } from "@/components/devices/device-form";
import { deviceState, nodesOf } from "@/components/devices/devices";
import { TunnelNotice } from "@/components/nodes/tunnel-notice";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import type { MeshClient, MeshClientConfigResponse, Node, TunnelSettings, User } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const FORM = "device-form";

function loadDevices() {
  return Promise.all([
    apiFetch<MeshClient[]>("/api/v1/clients"),
    apiFetch<Node[]>("/api/v1/nodes"),
    apiFetch<TunnelSettings>("/api/v1/tunnel/settings"),
    apiFetch<User[]>("/api/v1/users")
  ]);
}

export default function DevicesPage() {
  const { data, error, reload } = useResource(loadDevices, "Devices could not be loaded.");
  const [adding, setAdding] = useState(false);
  const [drawer, setDrawer] = useState({ open: false, id: 0, editing: false });
  const [config, setConfig] = useState<{ open: boolean; value: DeviceConfig | null }>({ open: false, value: null });
  const [confirm, setConfirm] = useState<{ open: boolean; action: "delete" | "rotate"; device?: MeshClient }>({
    open: false,
    action: "delete"
  });
  const { busy, run } = useAction();
  const [devices, nodes, tunnel, users] = data ?? [null, [], null, []];
  const shown = devices?.find((device) => device.id === drawer.id);

  const requestConfig = (path: string, failure: string, payload?: DevicePayload) =>
    run(async () => {
      const value = await apiFetch<MeshClientConfigResponse>(path, { method: "POST", body: payload && JSON.stringify(payload) });
      setConfig({ open: true, value: { name: value.client.name, config_text: value.config_text } });
    }, failure);

  const create = async (payload: DevicePayload) => {
    if (await requestConfig("/api/v1/clients", "The device could not be created.", payload)) {
      setAdding(false);
      await reload();
    }
  };

  const save = async (payload: DevicePayload) => {
    const path = `/api/v1/clients/${drawer.id}`;
    if (await run(() => apiFetch(path, { method: "PATCH", body: JSON.stringify(payload) }), "The device could not be saved.")) {
      setDrawer({ ...drawer, open: false });
      await reload();
    }
  };

  const confirmed = async () => {
    const { action, device } = confirm;
    if (!device) return;
    const path = `/api/v1/clients/${device.id}`;
    const done =
      action === "rotate"
        ? await requestConfig(`${path}/rotate`, "The config could not be created.")
        : await run(() => apiFetch(path, { method: "DELETE" }), "The device could not be deleted.");
    if (done) {
      setConfirm({ ...confirm, open: false });
      setDrawer({ ...drawer, open: false });
      await reload();
    }
  };

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <TunnelNotice tunnel={tunnel} />
      <Panel>
        <PanelHead title="Devices">
          <Button variant="primary" onClick={() => setAdding(true)}>
            New device
          </Button>
        </PanelHead>
        {devices ? (
          <DataTable
            items={devices}
            rowKey={(device) => device.id}
            main={(device) => ({
              title: device.name,
              sub: device.wg_tunnel_ip,
              icon: (
                <IconTile>
                  <IconDeviceMobile />
                </IconTile>
              ),
              onClick: () => setDrawer({ open: true, id: device.id, editing: false })
            })}
            columns={[
              {
                key: "person",
                label: "Belongs to",
                width: "minmax(0, 1.2fr)",
                show: "tablet",
                render: (device) =>
                  users.find((user) => user.id === device.user_id)?.email ?? <span className="muted">Nobody</span>
              },
              {
                key: "reach",
                label: "Networks behind",
                width: "minmax(0, 1fr)",
                show: "tablet",
                render: (device) =>
                  nodesOf(device, nodes)
                    .map((node) => node.name)
                    .join(", ") || <span className="muted">None</span>
              },
              {
                key: "state",
                label: "State",
                width: "minmax(150px, 0.8fr)",
                show: "all",
                render: (device) => {
                  const state = deviceState(device.outdated, device.wg_last_handshake);
                  return <Status tone={state.tone}>{state.text}</Status>;
                }
              }
            ]}
            actions={(device) => (
              <RowMenu
                label={`Actions for ${device.name}`}
                entries={[
                  {
                    label: "Edit",
                    icon: <IconPencil />,
                    onSelect: () => setDrawer({ open: true, id: device.id, editing: true })
                  },
                  {
                    label: "New config",
                    icon: <IconRefresh />,
                    onSelect: () => setConfirm({ open: true, action: "rotate", device })
                  },
                  "line",
                  {
                    label: "Delete",
                    icon: <IconTrash />,
                    danger: true,
                    onSelect: () => setConfirm({ open: true, action: "delete", device })
                  }
                ]}
              />
            )}
            empty="Phones and laptops that reach your services and networks through WireGuard."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>

      <Drawer
        open={adding}
        onClose={() => setAdding(false)}
        title="New device"
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={() => setAdding(false)} submitLabel="Create" />}
      >
        <DeviceForm id={FORM} nodes={nodes} users={users} onSubmit={(payload) => void create(payload)} />
      </Drawer>
      <DeviceDrawer
        open={drawer.open}
        device={shown}
        editing={drawer.editing}
        busy={busy}
        nodes={nodes}
        users={users}
        onEdit={() => setDrawer({ ...drawer, editing: true })}
        onSave={(payload) => void save(payload)}
        onRotate={() => setConfirm({ open: true, action: "rotate", device: shown })}
        onClose={() => setDrawer({ ...drawer, open: false })}
      />
      <ConfigDialog open={config.open} config={config.value} onClose={() => setConfig({ ...config, open: false })} />
      <ConfirmDialog
        open={confirm.open}
        onClose={() => setConfirm({ ...confirm, open: false })}
        onConfirm={() => void confirmed()}
        title={confirm.action === "rotate" ? `New config for ${confirm.device?.name}?` : `Delete ${confirm.device?.name}?`}
        confirmLabel={confirm.action === "rotate" ? "Create" : "Delete"}
        busy={busy}
      >
        <p>{confirm.action === "rotate" ? "The current config stops working right away." : "The device can no longer connect."}</p>
      </ConfirmDialog>
    </PageStack>
  );
}
