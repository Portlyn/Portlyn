import type { ReactNode } from "react";

import { accessOf, deviceState } from "@/components/devices/device-access";
import { DeviceForm, type DeviceDraft } from "@/components/devices/device-form";
import { DrawerFacts } from "@/components/nodes/drawer-facts";
import { Button } from "@/components/ui/button";
import { Drawer, DrawerButtons } from "@/components/ui/dialog";
import { Status } from "@/components/ui/status";
import { formatDateTime, hasDate } from "@/lib/format";
import type { MeshClient, Node } from "@/lib/types";

const FORM = "edit-device-form";

/** For example "homeserver, 192.168.1.0/24", one line per network. */
export function reachOf(device: MeshClient, nodes: Node[]) {
  return accessOf(device, nodes).map((value) => {
    const [id, network] = value.split(" ");
    return { node: nodes.find((node) => node.id === Number(id))?.name ?? "", network };
  });
}

export function DeviceDrawer({
  open,
  device,
  nodes,
  editing,
  busy,
  onEdit,
  onSave,
  onRotate,
  onClose
}: {
  open: boolean;
  device?: MeshClient;
  nodes: Node[];
  editing: boolean;
  busy: boolean;
  onEdit: () => void;
  onSave: (draft: DeviceDraft) => void;
  onRotate: () => void;
  onClose: () => void;
}) {
  const mono = (value?: string): ReactNode => (value ? <span className="mono">{value}</span> : "None");
  const state = device && deviceState(device);
  const reach = device ? reachOf(device, nodes) : [];
  return (
    <Drawer
      open={open && device !== undefined}
      onClose={onClose}
      title={device?.name}
      footer={
        editing ? (
          <DrawerButtons form={FORM} busy={busy} onCancel={onClose} />
        ) : (
          <>
            <Button variant={device?.outdated ? "primary" : "default"} onClick={onRotate}>
              New code
            </Button>
            <Button onClick={onEdit}>Edit</Button>
          </>
        )
      }
    >
      {device && editing ? <DeviceForm key={device.id} id={FORM} device={device} nodes={nodes} onSubmit={onSave} /> : null}
      {device && state && !editing ? (
        <DrawerFacts
          items={[
            [
              "Status",
              <Status key="status" tone={state.tone}>
                {state.label}
              </Status>
            ],
            [
              "Can reach",
              reach.length > 0
                ? reach.map(({ node, network }) => (
                    <div key={`${node} ${network}`}>
                      {node}, {mono(network)}
                    </div>
                  ))
                : "Nothing"
            ],
            hasDate(device.wg_last_handshake) && ["Last handshake", formatDateTime(device.wg_last_handshake)],
            ["Tunnel address", mono(device.wg_tunnel_ip)],
            device.description !== "" && ["Description", device.description],
            ["Added", formatDateTime(device.created_at)],
            ["Public key", mono(device.wg_public_key)]
          ]}
        />
      ) : null}
    </Drawer>
  );
}
