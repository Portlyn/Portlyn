"use client";

import { IconCopy, IconPencil, IconPlayerPause, IconPlayerPlay, IconTrash, IconUserPlus } from "@tabler/icons-react";

import { JoinLinks } from "@/components/ports/join-links";
import { portColumns } from "@/components/ports/port-columns";
import { PortForm } from "@/components/ports/port-form";
import { AppIcon } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { copyText, LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import type { Game } from "@/lib/games";
import type { JoinLink } from "@/lib/join";
import { formatPortRange, protocolLabel } from "@/lib/port-forwards";
import type { Node, PortForward, PortForwardPayload } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";

const FORM = "port-form";

export default function PortsPage() {
  const { data, error, reload } = useResource(
    () =>
      Promise.all([
        apiFetch<PortForward[]>("/api/v1/port-forwards"),
        apiFetch<Node[]>("/api/v1/nodes"),
        apiFetch<JoinLink[]>("/api/v1/join-links"),
        apiFetch<Game[]>("/api/v1/port-forwards/games")
      ]),
    "Ports could not be loaded.",
    10_000
  );
  const form = useLayer<PortForward>();
  const removal = useLayer<PortForward>();
  const invite = useLayer<PortForward>();
  const { busy, run } = useAction();
  const [items, nodes, links, games] = data ?? [null, [], [], []];

  const create = async (payloads: PortForwardPayload[]) => {
    const created: PortForward[] = [];
    try {
      for (const payload of payloads) {
        created.push(await apiFetch<PortForward>("/api/v1/port-forwards", { method: "POST", body: JSON.stringify(payload) }));
      }
    } catch (error) {
      await Promise.allSettled(created.map((item) => apiFetch(`/api/v1/port-forwards/${item.id}`, { method: "DELETE" })));
      throw error;
    }
  };

  const save = async (payloads: PortForwardPayload[]) => {
    const saved = await run(
      () =>
        form.item
          ? apiFetch(`/api/v1/port-forwards/${form.item.id}`, { method: "PATCH", body: JSON.stringify(payloads[0]) })
          : create(payloads),
      "The port could not be saved."
    );
    if (saved) {
      form.close();
      await reload();
    }
  };

  const toggle = async (item: PortForward) => {
    await run(
      () => apiFetch(`/api/v1/port-forwards/${item.id}`, { method: "PATCH", body: JSON.stringify({ enabled: !item.enabled }) }),
      "The port could not be changed."
    );
    await reload();
  };

  const remove = async () => {
    if (await run(() => apiFetch(`/api/v1/port-forwards/${removal.item?.id}`, { method: "DELETE" }), "The port could not be deleted.")) {
      removal.close();
      await reload();
    }
  };

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Ports">
          <Button variant="primary" onClick={() => form.show(null)}>
            New port
          </Button>
        </PanelHead>
        {items ? (
          <DataTable
            section="ports"
            items={items}
            rowKey={(item) => item.id}
            main={(item) => ({
              title: item.name,
              sub: `${formatPortRange(item.listen_port, item.port_count)} ${protocolLabel(item.protocol)}`,
              icon: <AppIcon hints={[item.game, item.name]} />,
              onClick: () => form.show(item)
            })}
            columns={portColumns(links)}
            actions={(item) => (
              <RowMenu
                label={`Actions for ${item.name}`}
                entries={[
                  ...(item.address
                    ? [{ label: "Copy address", icon: <IconCopy />, onSelect: () => void copyText(item.address ?? "") }]
                    : []),
                  { label: "Invite friends", icon: <IconUserPlus />, onSelect: () => invite.show(item) },
                  { label: "Edit", icon: <IconPencil />, onSelect: () => form.show(item) },
                  {
                    label: item.enabled ? "Pause" : "Resume",
                    icon: item.enabled ? <IconPlayerPause /> : <IconPlayerPlay />,
                    onSelect: () => void toggle(item)
                  },
                  "line",
                  { label: "Delete", icon: <IconTrash />, danger: true, onSelect: () => removal.show(item) }
                ]}
              />
            )}
            empty="Ports for game servers, SSH and everything else that is not a website."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>
      {items && (items.length > 0 || links.length > 0) ? <JoinLinks links={links} ports={items} form={invite} reload={reload} /> : null}

      <Drawer
        open={form.open}
        onClose={form.close}
        title={form.item ? form.item.name : "New port"}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel={form.item ? "Save" : "Create"} />}
        source={{ section: "ports", id: form.item?.id }}
      >
        <PortForm key={form.item?.id ?? "new"} id={FORM} item={form.item} nodes={nodes} games={games} onSubmit={(payloads) => void save(payloads)} />
      </Drawer>

      <ConfirmDialog
        open={removal.open}
        onClose={removal.close}
        onConfirm={() => void remove()}
        title={`Delete ${removal.item?.name}?`}
        busy={busy}
      >
        <p>Open connections are dropped.</p>
      </ConfirmDialog>
    </PageStack>
  );
}
