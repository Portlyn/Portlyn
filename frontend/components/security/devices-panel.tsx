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
import { type Speech, useSpeech } from "@/lib/language";
import type { MyDevice, MyDevices } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const FORM = "my-device-form";
const PATH = "/api/v1/me/devices";

function stateOf(device: MyDevice, { t, date }: Speech) {
  const { tone } = deviceState(device, device.last_handshake);
  switch (tone) {
    case "bad":
      return { tone, label: t("device.blocked") };
    case "warn":
      return { tone, label: t("device.outdated") };
    case "ok":
      return { tone, label: t("device.connected") };
    case "off":
      return { tone, label: t("device.lastConnected", { date: date(device.last_handshake, "") }) };
    default:
      return { tone, label: t("device.notConnected") };
  }
}

export function DevicesPanel() {
  const speech = useSpeech();
  const { t, date } = speech;
  const { data, error, reload } = useResource(() => apiFetch<MyDevices>(PATH), t("device.loadFailed"));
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
      t(device ? "device.renameFailed" : "device.addFailed")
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
            t("device.configFailed")
          )
        : await run(() => apiFetch(path, { method: "DELETE" }), t("device.removeFailed"));
    if (done) {
      setConfirm({ ...confirm, open: false });
      await reload();
    }
  };

  return (
    <Panel>
      <PanelHead title={t("device.title")}>
        {data.devices.length < data.limit ? <Button onClick={() => show()}>{t("device.add")}</Button> : null}
      </PanelHead>
      <DataTable
        items={data.devices}
        rowKey={(device) => device.id}
        main={(device) => ({
          title: device.name,
          sub: t("device.addedOn", { date: date(device.created_at, "") }),
          icon: (
            <IconTile>
              <IconDeviceMobile />
            </IconTile>
          )
        })}
        columns={[
          {
            key: "state",
            label: t("device.state"),
            width: "minmax(150px, 1fr)",
            show: "all",
            render: (device) => {
              const state = stateOf(device, speech);
              return <Status tone={state.tone}>{state.label}</Status>;
            }
          }
        ]}
        actions={(device) => (
          <RowMenu
            label={t("device.actions", { name: device.name })}
            entries={[
              { label: t("device.rename"), icon: <IconPencil />, onSelect: () => show(device) },
              { label: t("device.newConfig"), icon: <IconRefresh />, onSelect: () => setConfirm({ open: true, action: "rotate", device }) },
              "line",
              { label: t("action.remove"), icon: <IconTrash />, danger: true, onSelect: () => setConfirm({ open: true, action: "remove", device }) }
            ]}
          />
        )}
        empty={t("device.empty")}
      />

      <Drawer
        open={form.open}
        onClose={() => setForm({ ...form, open: false })}
        title={t(form.device ? "device.renameTitle" : "device.add")}
        footer={
          <DrawerButtons
            form={FORM}
            busy={busy}
            onCancel={() => setForm({ ...form, open: false })}
            submitLabel={t(form.device ? "action.save" : "action.add")}
          />
        }
      >
        <Form id={FORM} onSubmit={() => void save()}>
          <TextField
            label={t("device.name")}
            placeholder={t("device.nameExample")}
            value={form.name}
            onChange={(name) => setForm({ ...form, name })}
            error={checked && !form.name.trim() && t("device.nameMissing")}
          />
        </Form>
      </Drawer>
      <ConfigDialog open={config.open} config={config.value} onClose={() => setConfig({ ...config, open: false })} />
      <ConfirmDialog
        open={confirm.open}
        onClose={() => setConfirm({ ...confirm, open: false })}
        onConfirm={() => void confirmed()}
        title={t(confirm.action === "rotate" ? "device.confirmConfig" : "device.confirmRemove", { name: confirm.device?.name ?? "" })}
        confirmLabel={t(confirm.action === "rotate" ? "device.create" : "action.remove")}
        busy={busy}
      >
        <p>{t(confirm.action === "rotate" ? "device.confirmConfigText" : "device.confirmRemoveText")}</p>
      </ConfirmDialog>
    </Panel>
  );
}
