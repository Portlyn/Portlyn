"use client";

import { IconBan, IconCircleCheck, IconDeviceMobile, IconPencil, IconRefresh, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { ConfigDialog, type DeviceConfig } from "@/components/devices/config-dialog";
import { deviceState, toAccess } from "@/components/devices/device-access";
import { DeviceDrawer, ownerOf, reachOf } from "@/components/devices/device-drawer";
import { type DeviceDraft, DeviceForm } from "@/components/devices/device-form";
import { TunnelNotice } from "@/components/nodes/tunnel-notice";
import { useTunnelSetup } from "@/components/nodes/tunnel-setup";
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
  const { data, error, reload } = useResource(loadDevices, "Devices could not be loaded.", 10_000);
  const [adding, setAdding] = useState(false);
  const [drawer, setDrawer] = useState({ open: false, id: 0, editing: false });
  const [config, setConfig] = useState<{ open: boolean; value: DeviceConfig | null }>({ open: false, value: null });
  const [confirm, setConfirm] = useState<{ open: boolean; action: "delete" | "rotate" | "block"; device?: MeshClient }>({
    open: false,
    action: "delete"
  });
  const { busy, run } = useAction();
  const setup = useTunnelSetup();
  const [devices, nodes, tunnel, users] = data ?? [null, [], null, []];
  const verb = confirm.action === "block" ? "Block" : "Delete";
  const selected = devices?.find((device) => device.id === drawer.id);

  const showConfig = async (path: string, payload?: object) => {
    const value = await apiFetch<MeshClientConfigResponse>(path, { method: "POST", body: payload && JSON.stringify(payload) });
    setConfig({ open: true, value: { name: value.client.name, config_text: value.config_text } });
  };

  /** Shares the local networks that were picked and returns the rest of the request. */
  const prepare = async ({ selected: picked, ...rest }: DeviceDraft) => {
    const { access, share } = toAccess(picked, nodes);
    for (const { id, networks } of share) {
      await apiFetch(`/api/v1/nodes/${id}`, { method: "PATCH", body: JSON.stringify({ advertised_subnets: networks.join(",") }) });
    }
    return { ...rest, ...access };
  };

  const create = (draft: DeviceDraft) =>
    void run(async () => {
      const done = await setup.withTunnel(async () => showConfig("/api/v1/clients", await prepare(draft)));
      if (done) {
        setAdding(false);
        await reload();
      }
    }, "The device could not be created.");

  const save = (draft: DeviceDraft) =>
    void run(async () => {
      const path = `/api/v1/clients/${drawer.id}`;
      const saved = await apiFetch<MeshClient>(path, { method: "PATCH", body: JSON.stringify(await prepare(draft)) });
      setDrawer({ ...drawer, editing: false });
      if (selected?.wg_public_key && !saved.wg_public_key) {
        await showConfig(`${path}/rotate`);
      }
      await reload();
    }, "The device could not be saved.");

  const setEnabled = (device: MeshClient, enabled: boolean) =>
    run(
      () => apiFetch(`/api/v1/clients/${device.id}`, { method: "PATCH", body: JSON.stringify({ enabled }) }),
      enabled ? "The device could not be unblocked." : "The device could not be blocked."
    );

  const confirmed = async () => {
    const { action, device } = confirm;
    if (!device) return;
    const path = `/api/v1/clients/${device.id}`;
    const done =
      action === "rotate"
        ? await run(() => showConfig(`${path}/rotate`), "The config could not be created.")
        : action === "block"
          ? await setEnabled(device, false)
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
      <TunnelNotice tunnel={tunnel} needed={devices !== null && devices.length > 0} />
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
                  ownerOf(device, users) ?? <span className="muted">Nobody</span>
              },
              {
                key: "reach",
                label: "Can reach",
                width: "minmax(0, 1.4fr)",
                show: "tablet",
                render: (device) =>
                  reachOf(device, nodes)
                    .map(({ node, network }) => `${node}, ${network}`)
                    .join("; ") || <span className="muted">Services only</span>
              },
              {
                key: "status",
                label: "Status",
                width: "minmax(140px, 0.8fr)",
                wrap: true,
                render: (device) => {
                  const state = deviceState(device, device.wg_last_handshake);
                  return <Status tone={state.tone}>{state.label}</Status>;
                }
              }
            ]}
            actions={(device) => (
              <RowMenu
                label={`Actions for ${device.name}`}
                entries={[
                  { label: "Edit", icon: <IconPencil />, onSelect: () => setDrawer({ open: true, id: device.id, editing: true }) },
                  {
                    label: "New config",
                    icon: <IconRefresh />,
                    onSelect: () => setConfirm({ open: true, action: "rotate", device })
                  },
                  "line",
                  device.enabled
                    ? { label: "Block", icon: <IconBan />, danger: true, onSelect: () => setConfirm({ open: true, action: "block", device }) }
                    : { label: "Unblock", icon: <IconCircleCheck />, onSelect: () => void setEnabled(device, true).then(reload) },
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
        <DeviceForm id={FORM} nodes={nodes} users={users} onSubmit={create}>
          {setup.field}
        </DeviceForm>
      </Drawer>
      <DeviceDrawer
        open={drawer.open}
        device={selected}
        nodes={nodes}
        users={users}
        editing={drawer.editing}
        busy={busy}
        onEdit={() => setDrawer({ ...drawer, editing: true })}
        onSave={save}
        onRotate={() => setConfirm({ open: true, action: "rotate", device: selected })}
        onClose={() => setDrawer({ ...drawer, open: false })}
      />
      <ConfigDialog open={config.open} config={config.value} onClose={() => setConfig({ ...config, open: false })} />
      <ConfirmDialog
        open={confirm.open}
        onClose={() => setConfirm({ ...confirm, open: false })}
        onConfirm={() => void confirmed()}
        title={confirm.action === "rotate" ? `New config for ${confirm.device?.name}?` : `${verb} ${confirm.device?.name}?`}
        confirmLabel={confirm.action === "rotate" ? "Create" : verb}
        busy={busy}
      >
        <p>{confirm.action === "rotate" ? "The current one stops working right away." : "The device can no longer connect."}</p>
      </ConfirmDialog>
    </PageStack>
  );
}
