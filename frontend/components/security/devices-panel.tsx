"use client";

import { IconDeviceMobile, IconPencil, IconRefresh, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { type DeviceConfig, ConfigDialog } from "@/components/devices/config-dialog";
import { deviceState } from "@/components/devices/device-access";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { Form, TextField } from "@/components/ui/field";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { formatDateTime } from "@/lib/format";
import type { MyDevice, MyDevices } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const FORM = "my-device-form";
const PATH = "/api/v1/me/devices";

export function DevicesPanel() {
  const { data, error, reload } = useResource(() => apiFetch<MyDevices>(PATH), "Your devices could not be loaded.");
  const [form, setForm] = useState<{ open: boolean; device?: MyDevice; name: string }>({ open: false, name: "" });
  const [checked, setChecked] = useState(false);
  const [confirm, setConfirm] = useState<{ open: boolean; action: "remove" | "rotate"; device?: MyDevice }>({ open: false, action: "remove" });
  const [config, setConfig] = useState<{ open: boolean; value: DeviceConfig | null }>({ open: false, value: null });
  const { busy, run } = useAction();

  if (error) return <LoadError message={error} onRetry={() => void reload()} />;
  if (!data || (data.limit === 0 && data.devices.length === 0)) return null;

  const show = (device?: MyDevice) => {
    setChecked(false);
    setForm({ open: true, device, name: device?.name ?? "" });
  };
  const save = async () => {
    const name = form.name.trim();
    if (!name) {
      setChecked(true);
      return;
    }
    const { device } = form;
    const body = JSON.stringify({ name });
    const done = await run(
      async () => {
        if (device) {
          await apiFetch(`${PATH}/${device.id}`, { method: "PATCH", body });
        } else {
          setConfig({ open: true, value: await apiFetch<DeviceConfig>(PATH, { method: "POST", body }) });
        }
      },
      device ? "The device could not be renamed." : "The device could not be added."
    );
    if (done) {
      setForm({ ...form, open: false });
      await reload();
    }
  };
  const confirmed = async () => {
    const { action, device } = confirm;
    if (!device) return;
    const path = `${PATH}/${device.id}`;
    const done =
      action === "rotate"
        ? await run(
            async () => setConfig({ open: true, value: await apiFetch<DeviceConfig>(`${path}/rotate`, { method: "POST" }) }),
            "The config could not be created."
          )
        : await run(() => apiFetch(path, { method: "DELETE" }), "The device could not be removed.");
    if (done) {
      setConfirm({ ...confirm, open: false });
      await reload();
    }
  };

  return (
    <Panel>
      <PanelHead title="My devices">
        {data.devices.length < data.limit ? <Button onClick={() => show()}>Add device</Button> : null}
      </PanelHead>
      <DataTable
        items={data.devices}
        rowKey={(device) => device.id}
        main={(device) => ({
          title: device.name,
          sub: `Added ${formatDateTime(device.created_at)}`,
          icon: (
            <IconTile>
              <IconDeviceMobile />
            </IconTile>
          )
        })}
        columns={[
          {
            key: "state",
            label: "State",
            width: "minmax(150px, 1fr)",
            show: "all",
            render: (device) => {
              const state = deviceState(device.outdated, device.last_handshake);
              return <Status tone={state.tone}>{state.label}</Status>;
            }
          }
        ]}
        actions={(device) => (
          <RowMenu
            label={`Actions for ${device.name}`}
            entries={[
              { label: "Rename", icon: <IconPencil />, onSelect: () => show(device) },
              { label: "New config", icon: <IconRefresh />, onSelect: () => setConfirm({ open: true, action: "rotate", device }) },
              "line",
              { label: "Remove", icon: <IconTrash />, danger: true, onSelect: () => setConfirm({ open: true, action: "remove", device }) }
            ]}
          />
        )}
        empty="Phones and laptops that open your services without signing in."
      />

      <Drawer
        open={form.open}
        onClose={() => setForm({ ...form, open: false })}
        title={form.device ? "Rename device" : "Add device"}
        footer={
          <DrawerButtons
            form={FORM}
            busy={busy}
            onCancel={() => setForm({ ...form, open: false })}
            submitLabel={form.device ? "Save" : "Add"}
          />
        }
      >
        <Form id={FORM} onSubmit={() => void save()}>
          <TextField
            label="Name"
            placeholder="Phone"
            value={form.name}
            onChange={(name) => setForm({ ...form, name })}
            error={checked && !form.name.trim() && "A name is needed"}
          />
        </Form>
      </Drawer>
      <ConfigDialog open={config.open} config={config.value} onClose={() => setConfig({ ...config, open: false })} />
      <ConfirmDialog
        open={confirm.open}
        onClose={() => setConfirm({ ...confirm, open: false })}
        onConfirm={() => void confirmed()}
        title={confirm.action === "rotate" ? `New config for ${confirm.device?.name}?` : `Remove ${confirm.device?.name}?`}
        confirmLabel={confirm.action === "rotate" ? "Create" : "Remove"}
        busy={busy}
      >
        <p>{confirm.action === "rotate" ? "The current config stops working right away." : "The device can no longer connect."}</p>
      </ConfirmDialog>
    </Panel>
  );
}
