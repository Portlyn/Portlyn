import { DrawerFacts } from "@/components/nodes/drawer-facts";
import { Button } from "@/components/ui/button";
import { Drawer } from "@/components/ui/dialog";
import { formatDateTime, hasDate } from "@/lib/format";
import type { MeshClient, Node } from "@/lib/types";

export function nodesOf(device: MeshClient, nodes: Node[]) {
  const ids = (device.allowed_node_ids ?? "").split(",").filter(Boolean).map(Number);
  return nodes.filter((node) => ids.includes(node.id));
}

export function networksOf(device: MeshClient) {
  return (device.wg_allowed_ips ?? "").split(",").filter(Boolean).join(", ");
}

export function DeviceDrawer({
  open,
  device,
  nodes,
  onRotate,
  onClose
}: {
  open: boolean;
  device?: MeshClient;
  nodes: Node[];
  onRotate: () => void;
  onClose: () => void;
}) {
  const mono = (value?: string) => (value ? <span className="mono">{value}</span> : "None");
  return (
    <Drawer
      open={open && device !== undefined}
      onClose={onClose}
      title={device?.name}
      footer={<Button onClick={onRotate}>New config</Button>}
    >
      {device ? (
        <DrawerFacts
          items={[
            [
              "Can reach",
              nodesOf(device, nodes)
                .map((node) => node.name)
                .join(", ") || "Nothing"
            ],
            ["Networks", mono(networksOf(device))],
            ["Tunnel address", mono(device.wg_tunnel_ip)],
            hasDate(device.wg_last_handshake) && ["Last handshake", formatDateTime(device.wg_last_handshake)],
            device.description !== "" && ["Description", device.description],
            ["Added", formatDateTime(device.created_at)],
            ["Public key", mono(device.wg_public_key)]
          ]}
        />
      ) : null}
    </Drawer>
  );
}
