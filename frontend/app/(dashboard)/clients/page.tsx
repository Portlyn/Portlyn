"use client";

import { IconDeviceMobile, IconRefresh, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { ConfigDialog } from "@/components/devices/config-dialog";
import { DeviceDrawer, networksOf, nodesOf } from "@/components/devices/device-drawer";
import { DeviceForm, type DevicePayload } from "@/components/devices/device-form";
import { TunnelNotice } from "@/components/nodes/tunnel-notice";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { formatRelative } from "@/lib/format";
import type { MeshClient, MeshClientConfigResponse, Node, TunnelSettings } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const FORM = "device-form";

function loadDevices() {
  return Promise.all([
    apiFetch<MeshClient[]>("/api/v1/clients"),
    apiFetch<Node[]>("/api/v1/nodes"),
    apiFetch<TunnelSettings>("/api/v1/tunnel/settings")
  ]);
}

export default function DevicesPage() {
  const { data, error, reload } = useResource(loadDevices, "Devices could not be loaded.");
  const [adding, setAdding] = useState(false);
  const [drawer, setDrawer] = useState({ open: false, id: 0 });
  const [config, setConfig] = useState<{ open: boolean; value: MeshClientConfigResponse | null }>({ open: false, value: null });
  const [confirm, setConfirm] = useState<{ open: boolean; action: "delete" | "rotate"; device?: MeshClient }>({
    open: false,
    action: "delete"
  });
  const { busy, run } = useAction();
  const [devices, nodes, tunnel] = data ?? [null, [], null];

  const requestConfig = (path: string, failure: string, payload?: DevicePayload) =>
    run(async () => {
      const value = await apiFetch<MeshClientConfigResponse>(path, { method: "POST", body: payload && JSON.stringify(payload) });
      setConfig({ open: true, value });
    }, failure);

  const create = async (payload: DevicePayload) => {
    if (await requestConfig("/api/v1/clients", "The device could not be created.", payload)) {
      setAdding(false);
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
              onClick: () => setDrawer({ open: true, id: device.id })
            })}
            columns={[
              {
                key: "reach",
                label: "Can reach",
                width: "minmax(0, 1.4fr)",
                show: "tablet",
                render: (device) => {
                  const names = nodesOf(device, nodes).map((node) => node.name);
                  return (
                    <>
                      {names.join(", ") || "Nothing"}
                      {networksOf(device) ? <span className="muted">, {networksOf(device)}</span> : null}
                    </>
                  );
                }
              },
              {
                key: "added",
                label: "Added",
                width: "minmax(110px, 0.6fr)",
                show: "tablet",
                render: (device) => <span className="muted">{formatRelative(device.created_at)}</span>
              }
            ]}
            actions={(device) => (
              <RowMenu
                label={`Actions for ${device.name}`}
                entries={[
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
            empty="Phones and laptops that reach your networks through WireGuard."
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
        <DeviceForm id={FORM} nodes={nodes} onSubmit={(payload) => void create(payload)} />
      </Drawer>
      <DeviceDrawer
        open={drawer.open}
        device={devices?.find((device) => device.id === drawer.id)}
        nodes={nodes}
        onRotate={() => setConfirm({ open: true, action: "rotate", device: devices?.find((device) => device.id === drawer.id) })}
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
