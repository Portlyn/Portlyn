"use client";

import { DrawerFacts } from "@/components/nodes/drawer-facts";
import { type NodeChanges, NodeForm } from "@/components/nodes/node-form";
import { nodeRemedy, nodeState, nodeUse, plainVersion, subnetsOf } from "@/components/nodes/nodes";
import { Button, LinkButton } from "@/components/ui/button";
import { Drawer, DrawerButtons } from "@/components/ui/dialog";
import type { Fact } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { formatDateTime, formatNumber, hasDate } from "@/lib/format";
import { formatBytes } from "@/lib/port-forwards";
import type { Node, PortForward, Service } from "@/lib/types";

const FORM = "node-form";

function mono(value?: string) {
  return <span className="mono">{value}</span>;
}

function heartbeatResult(node: Node) {
  if (node.last_heartbeat_error) {
    const reason = node.last_heartbeat_error === "invalid_token" ? "Rejected, wrong token or certificate" : node.last_heartbeat_error;
    return hasDate(node.heartbeat_failed_at) ? `${reason}, ${formatDateTime(node.heartbeat_failed_at)}` : reason;
  }
  if (!node.last_heartbeat_code) {
    return "None yet";
  }
  return node.last_heartbeat_code < 400 ? "OK" : `Error ${node.last_heartbeat_code}`;
}

function mainFacts(node: Node, services: Service[], ports: PortForward[]): Fact[] {
  const state = nodeState(node);
  const use = nodeUse(node, services, ports);
  const subnets = subnetsOf(node);
  const remedy = nodeRemedy(node);
  return [
    [
      "Status",
      <Status key="status" tone={state.tone}>
        {state.label}
      </Status>
    ],
    remedy !== null && ["What to do", remedy],
    node.status !== "online" && node.last_heartbeat_error !== "" && ["Problem", heartbeatResult(node)],
    ["Last seen", formatDateTime(node.last_seen_at)],
    ["Tunnel address", node.wg_tunnel_ip ? mono(node.wg_tunnel_ip) : "None"],
    node.wg_tunnel_ip !== "" && ["Traffic", `${formatBytes(node.wg_rx_bytes ?? 0)} in, ${formatBytes(node.wg_tx_bytes ?? 0)} out`],
    node.wg_tunnel_ip !== "" && ["Last handshake", formatDateTime(node.wg_last_handshake)],
    ["Shared networks", subnets.length > 0 ? mono(subnets.join(", ")) : "None"],
    use.services.length > 0 && [
      "Services",
      use.services.map((service, index) => (
        <span key={service.id}>
          {index > 0 ? ", " : null}
          <LinkButton variant="link" href={`/services/detail?id=${service.id}`}>
            {service.name}
          </LinkButton>
        </span>
      ))
    ],
    use.ports.length > 0 && [
      "Ports",
      <LinkButton key="ports" variant="link" href="/ports">
        {use.ports.map((port) => port.name).join(", ")}
      </LinkButton>
    ],
    node.description !== "" && ["Description", node.description]
  ];
}

const platforms: Record<string, string> = { linux: "Linux", darwin: "macOS", windows: "Windows", docker: "Docker" };

function technicalFacts(node: Node): Fact[] {
  return [
    Boolean(node.platform) && ["Runs on", platforms[node.platform ?? ""] ?? node.platform],
    ["Version", node.version ? plainVersion(node.version) : "Unknown"],
    ["Heartbeat from", node.last_heartbeat_ip ? mono(node.last_heartbeat_ip) : "None yet"],
    ["Result", heartbeatResult(node)],
    node.heartbeat_endpoint !== "" && ["Heartbeat path", mono(node.heartbeat_endpoint)],
    ["Signs in with", node.heartbeat_auth_mode === "mtls" ? "Client certificate" : "Token"],
    node.mtls_cert_sha256 !== "" && ["Fingerprint", mono(node.mtls_cert_sha256)],
    Boolean(node.wg_public_key) && ["Public key", mono(node.wg_public_key)],
    node.load > 0 && ["Load", formatNumber(node.load)],
    node.bandwidth_in_kbps + node.bandwidth_out_kbps > 0 && [
      "Bandwidth",
      `${formatNumber(node.bandwidth_in_kbps, 0)} kbps in, ${formatNumber(node.bandwidth_out_kbps, 0)} kbps out`
    ],
    ["Added", `${formatDateTime(node.created_at)}, ${node.enrollment_token_id ? "with an install command" : "by hand"}`]
  ];
}

export function NodeDrawer({
  open,
  node,
  nodes,
  editing,
  busy,
  services,
  ports,
  onEdit,
  onRevoke,
  onInstall,
  onSave,
  onClose
}: {
  open: boolean;
  node?: Node;
  nodes: Node[];
  editing: boolean;
  busy: boolean;
  services: Service[];
  ports: PortForward[];
  onEdit: () => void;
  onRevoke: () => void;
  onInstall: () => void;
  onSave: (changes: NodeChanges) => void;
  onClose: () => void;
}) {
  return (
    <Drawer
      open={open && node !== undefined}
      onClose={onClose}
      title={node?.name}
      source={editing && node ? { section: "nodes", id: node.id } : undefined}
      footer={
        editing ? (
          <DrawerButtons form={FORM} busy={busy} onCancel={onClose} />
        ) : (
          <>
            {node?.wg_public_key ? (
              <Button variant="danger" onClick={onRevoke}>
                Revoke tunnel
              </Button>
            ) : null}
            <Button onClick={onInstall} busy={busy}>
              Install again
            </Button>
            <Button onClick={onEdit}>Edit</Button>
          </>
        )
      }
    >
      {node && editing ? <NodeForm key={node.id} id={FORM} node={node} nodes={nodes} onSubmit={onSave} /> : null}
      {node && !editing ? <DrawerFacts items={mainFacts(node, services, ports)} technical={technicalFacts(node)} /> : null}
    </Drawer>
  );
}
