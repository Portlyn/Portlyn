"use client";

import { IconDownload, IconPencil, IconPlugConnectedX, IconServer2, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { AddNode } from "@/components/nodes/add-node";
import { InstallDialog } from "@/components/nodes/install-dialog";
import { NodeDrawer } from "@/components/nodes/node-drawer";
import type { NodeChanges } from "@/components/nodes/node-form";
import { isOlder, nodeState, nodeUse, openTokens, plainVersion, subnetsOf } from "@/components/nodes/nodes";
import { OpenTokens } from "@/components/nodes/open-tokens";
import { TunnelNotice } from "@/components/nodes/tunnel-notice";
import { UninstallCommand } from "@/components/nodes/uninstall-command";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { SearchInput } from "@/components/ui/field";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import type {
  Node,
  NodeEnrollmentToken,
  NodeEnrollmentTokenCreateResponse,
  PortForward,
  Service,
  TunnelSettings,
  UpdateStatus
} from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const SEARCH_FROM = 9;

function loadNodes() {
  return Promise.all([
    apiFetch<Node[]>("/api/v1/nodes"),
    apiFetch<NodeEnrollmentToken[]>("/api/v1/node-enrollment-tokens"),
    apiFetch<TunnelSettings>("/api/v1/tunnel/settings")
  ]);
}

/** Kept apart because the services answer slowly while the hub checks their targets. */
function loadUse() {
  return Promise.all([apiFetch<Service[]>("/api/v1/services"), apiFetch<PortForward[]>("/api/v1/port-forwards")]);
}

function nodeColumns(release?: string): Column<Node>[] {
  return [
    {
      key: "subnets",
      label: "Shared networks",
      width: "minmax(0, 1.2fr)",
      show: "desktop",
      render: (node) => {
        const subnets = subnetsOf(node).join(", ");
        return subnets ? (
          <span className="mono" title={subnets}>
            {subnets}
          </span>
        ) : (
          <span className="muted">None</span>
        );
      }
    },
    {
      key: "version",
      label: "Version",
      width: "minmax(0, 1fr)",
      show: "tablet",
      render: (node) => (
        <>
          {node.version ? plainVersion(node.version) : "Unknown"}
          {isOlder(node.version, release) ? <span className="muted">, update available</span> : null}
        </>
      )
    },
    {
      key: "status",
      label: "Status",
      width: "minmax(150px, 1.1fr)",
      wrap: true,
      render: (node) => {
        const state = nodeState(node);
        return <Status tone={state.tone}>{state.label}</Status>;
      }
    }
  ];
}

export default function NodesPage() {
  const { data, error, reload } = useResource(loadNodes, "Nodes could not be loaded.", 10_000);
  const usage = useResource(loadUse, "Services and ports could not be loaded.");
  const update = useResource(() => apiFetch<UpdateStatus>("/api/v1/system/update"), "");
  const [query, setQuery] = useState("");
  const [adding, setAdding] = useState(false);
  const [drawer, setDrawer] = useState({ open: false, id: 0, editing: false });
  const [confirm, setConfirm] = useState<{ open: boolean; action: "delete" | "revoke"; node?: Node }>({ open: false, action: "delete" });
  const [install, setInstall] = useState<{ open: boolean; created: NodeEnrollmentTokenCreateResponse | null }>({ open: false, created: null });
  const { busy, run } = useAction();
  const [nodes, tokens, tunnel] = data ?? [null, [], null];
  const [services, ports] = usage.data ?? [[], []];

  const found = nodes?.filter((node) =>
    [node.name, node.description, node.advertised_subnets, nodeState(node).label, node.version].some((value) =>
      value?.toLowerCase().includes(query.trim().toLowerCase())
    )
  );

  const save = async (changes: NodeChanges) => {
    const done = await run(
      () => apiFetch(`/api/v1/nodes/${drawer.id}`, { method: "PATCH", body: JSON.stringify(changes) }),
      "The node could not be saved."
    );
    if (done) {
      setDrawer({ ...drawer, open: false });
      await reload();
    }
  };

  const showInstall = async (created: NodeEnrollmentTokenCreateResponse) => {
    setAdding(false);
    setDrawer({ ...drawer, open: false });
    setInstall({ open: true, created });
    await reload();
  };

  const installAgain = (node: Node) =>
    void run(async () => {
      await showInstall(
        await apiFetch<NodeEnrollmentTokenCreateResponse>("/api/v1/node-enrollment-tokens", {
          method: "POST",
          body: JSON.stringify({ node_id: node.id, ttl_seconds: 86_400 })
        })
      );
    }, "The install command could not be created.");

  const confirmed = async () => {
    const { action, node } = confirm;
    if (!node) return;
    const done =
      action === "delete"
        ? await run(() => apiFetch(`/api/v1/nodes/${node.id}`, { method: "DELETE" }), "The node could not be deleted.")
        : await run(() => apiFetch(`/api/v1/nodes/${node.id}/wg-tunnel`, { method: "DELETE" }), "The tunnel could not be revoked.");
    if (done) {
      setConfirm({ ...confirm, open: false });
      if (action === "delete") {
        setDrawer({ ...drawer, open: false });
      }
      await reload();
    }
  };

  const selected = nodes?.find((node) => node.id === drawer.id);
  const use = confirm.node ? nodeUse(confirm.node, services, ports) : null;
  const used = use ? use.services.length + use.ports.length > 0 : false;

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {usage.error ? <LoadError message={usage.error} onRetry={usage.reload} /> : null}
      <TunnelNotice tunnel={tunnel} needed={nodes !== null && nodes.length > 0} />
      <Panel>
        <PanelHead title="Nodes">
          {nodes && nodes.length >= SEARCH_FROM ? <SearchInput value={query} onChange={setQuery} label="Search nodes" /> : null}
          <Button variant="primary" onClick={() => setAdding(true)}>
            Add node
          </Button>
        </PanelHead>
        {found ? (
          <DataTable
            section="nodes"
            items={found}
            rowKey={(node) => node.id}
            main={(node) => ({
              title: node.name,
              sub: usage.data ? nodeUse(node, services, ports).label : "\u00a0",
              icon: (
                <IconTile>
                  <IconServer2 />
                </IconTile>
              ),
              onClick: () => setDrawer({ open: true, id: node.id, editing: false })
            })}
            columns={nodeColumns(update.data?.latest_version ?? update.data?.current_version)}
            actions={(node) => (
              <RowMenu
                label={`Actions for ${node.name}`}
                entries={[
                  { label: "Edit", icon: <IconPencil />, onSelect: () => setDrawer({ open: true, id: node.id, editing: true }) },
                  { label: "Install again", icon: <IconDownload />, onSelect: () => installAgain(node) },
                  node.wg_public_key
                    ? {
                        label: "Revoke tunnel",
                        icon: <IconPlugConnectedX />,
                        onSelect: () => setConfirm({ open: true, action: "revoke", node })
                      }
                    : null,
                  "line",
                  {
                    label: "Delete",
                    icon: <IconTrash />,
                    danger: true,
                    onSelect: () => setConfirm({ open: true, action: "delete", node })
                  }
                ]}
              />
            )}
            empty={query ? "No node matches the search." : "Nodes connect servers in other networks, for example at home behind a router."}
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>
      <OpenTokens tokens={openTokens(tokens)} reload={reload} />

      <AddNode open={adding} onClose={() => setAdding(false)} onCreated={(created) => void showInstall(created)} />
      <InstallDialog
        open={install.open}
        created={install.created}
        tokens={tokens}
        nodes={nodes ?? []}
        tunnel={tunnel}
        reload={reload}
        onClose={() => setInstall({ ...install, open: false })}
      />
      <NodeDrawer
        open={drawer.open}
        node={selected}
        nodes={nodes ?? []}
        editing={drawer.editing}
        busy={busy}
        services={services}
        ports={ports}
        onEdit={() => setDrawer({ ...drawer, editing: true })}
        onRevoke={() => setConfirm({ open: true, action: "revoke", node: selected })}
        onInstall={() => selected && installAgain(selected)}
        onSave={(changes) => void save(changes)}
        onClose={() => setDrawer({ ...drawer, open: false })}
      />
      <ConfirmDialog
        open={confirm.open}
        onClose={() => setConfirm({ ...confirm, open: false })}
        onConfirm={() => void confirmed()}
        title={confirm.action === "delete" ? `Delete ${confirm.node?.name}?` : `Revoke the tunnel of ${confirm.node?.name}?`}
        confirmLabel={confirm.action === "delete" ? "Delete" : "Revoke"}
        busy={busy}
      >
        {confirm.action === "revoke" ? (
          <p>The node has to be installed again before {used ? `${use?.label} on it can be reached` : "it can be used"}.</p>
        ) : (
          <>
            {used ? <p>{use?.label} on this node can no longer be reached.</p> : null}
            {confirm.node && confirm.node.tunnel_status !== "connected" && confirm.node.last_heartbeat_at ? (
              <UninstallCommand node={confirm.node} />
            ) : null}
          </>
        )}
      </ConfirmDialog>
    </PageStack>
  );
}
