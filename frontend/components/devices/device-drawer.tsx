import type { ReactNode } from "react";

import { accessOf, deviceState } from "@/components/devices/device-access";
import { type DeviceDraft, DeviceForm } from "@/components/devices/device-form";
import { DrawerFacts } from "@/components/nodes/drawer-facts";
import { Button } from "@/components/ui/button";
import { Drawer, DrawerButtons } from "@/components/ui/dialog";
import { Status } from "@/components/ui/status";
import { formatDateTime, hasDate } from "@/lib/format";
import type { MeshClient, Node, User } from "@/lib/types";

const FORM = "edit-device-form";

/** For example "homeserver, 192.168.1.0/24", one line per network. */
export function reachOf(device: MeshClient, nodes: Node[]) {
  return accessOf(device, nodes).map((value) => {
    const [id, network] = value.split(" ");
    return { node: nodes.find((node) => node.id === Number(id))?.name ?? "", network };
  });
}

export function ownerOf(device: MeshClient, users: User[]) {
  return users.find((user) => user.id === device.user_id)?.email;
}

export function DeviceDrawer({
  open,
  device,
  editing,
  busy,
  nodes,
  users,
  onEdit,
  onRotate,
  onSave,
  onClose
}: {
  open: boolean;
  device?: MeshClient;
  editing: boolean;
  busy: boolean;
  nodes: Node[];
  users: User[];
  onEdit: () => void;
  onRotate: () => void;
  onSave: (draft: DeviceDraft) => void;
  onClose: () => void;
}) {
  const mono = (value?: string): ReactNode => (value ? <span className="mono">{value}</span> : "None");
  const state = device && deviceState(device.outdated, device.wg_last_handshake);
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
              New config
            </Button>
            <Button onClick={onEdit}>Edit</Button>
          </>
        )
      }
    >
      {device && editing ? <DeviceForm key={device.id} id={FORM} device={device} nodes={nodes} users={users} onSubmit={onSave} /> : null}
      {device && state && !editing ? (
        <DrawerFacts
          items={[
            [
              "Status",
              <Status key="status" tone={state.tone}>
                {state.label}
              </Status>
            ],
            ["Belongs to", ownerOf(device, users) ?? "Nobody"],
            [
              "Can reach",
              reach.length > 0
                ? reach.map(({ node, network }) => (
                    <div key={`${node} ${network}`}>
                      {node}, {mono(network)}
                    </div>
                  ))
                : "Services only"
            ],
            device.ports !== "" && ["Only these ports", mono(device.ports)],
            hasDate(device.wg_last_handshake) && ["Last handshake", formatDateTime(device.wg_last_handshake)],
            device.description !== "" && ["Description", device.description],
            ["Added", formatDateTime(device.created_at)]
          ]}
          technical={[
            ["Tunnel address", mono(device.wg_tunnel_ip)],
            ["Public key", mono(device.wg_public_key)]
          ]}
        />
      ) : null}
    </Drawer>
  );
}
