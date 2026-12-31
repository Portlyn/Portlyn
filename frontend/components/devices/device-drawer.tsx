import { DeviceForm, type DevicePayload } from "@/components/devices/device-form";
import { deviceState, networksOf, nodesOf } from "@/components/devices/devices";
import { DrawerFacts } from "@/components/nodes/drawer-facts";
import { Button } from "@/components/ui/button";
import { Drawer, DrawerButtons } from "@/components/ui/dialog";
import { Status } from "@/components/ui/status";
import { formatDateTime, hasDate } from "@/lib/format";
import type { MeshClient, Node, User } from "@/lib/types";

const FORM = "edit-device-form";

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
  onSave: (payload: DevicePayload) => void;
  onClose: () => void;
}) {
  const mono = (value?: string) => <span className="mono">{value}</span>;
  const state = device && deviceState(device.outdated, device.wg_last_handshake);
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
            <Button onClick={onRotate}>New config</Button>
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
              "State",
              <Status key="state" tone={state.tone}>
                {state.text}
              </Status>
            ],
            ["Belongs to", users.find((user) => user.id === device.user_id)?.email ?? "Nobody"],
            [
              "Networks behind",
              nodesOf(device, nodes)
                .map((node) => node.name)
                .join(", ") || "None"
            ],
            networksOf(device, nodes).length > 0 && ["Networks", mono(networksOf(device, nodes).join(", "))],
            device.ports !== "" && ["Only these ports", mono(device.ports)],
            hasDate(device.wg_last_handshake) && ["Last seen", formatDateTime(device.wg_last_handshake)],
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
