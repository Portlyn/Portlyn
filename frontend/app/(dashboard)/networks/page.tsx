"use client";

import { IconMapPin, IconPencil, IconTrash } from "@tabler/icons-react";

import { InUseDialog } from "@/components/domains/in-use-dialog";
import { NetworkForm } from "@/components/networks/network-form";
import { type networkPayload, networkState, networkSubtitle } from "@/components/networks/networks";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import type { NamedNetwork, Node } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";

const FORM = "network-form";

const columns: Column<NamedNetwork>[] = [
  {
    key: "current",
    label: "Contains",
    width: "minmax(0, 1.4fr)",
    render: (item) => {
      const state = networkState(item);
      return <Status tone={state.tone}>{state.text}</Status>;
    }
  },
  {
    key: "used",
    label: "Used by",
    width: "minmax(0, 1fr)",
    show: "tablet",
    render: (item) => item.used_by.join(", ") || <span className="muted">Nothing</span>
  }
];

export default function NetworksPage() {
  const { data, error, reload } = useResource(
    () => Promise.all([apiFetch<NamedNetwork[]>("/api/v1/networks"), apiFetch<Node[]>("/api/v1/nodes")]),
    "The networks could not be loaded.",
    15_000
  );
  const form = useLayer<NamedNetwork>();
  const removal = useLayer<NamedNetwork>();
  const { busy, run } = useAction();
  const [items, nodes] = data ?? [null, []];

  const save = async (payload: ReturnType<typeof networkPayload>) => {
    const saved = await run(
      () =>
        apiFetch(form.item ? `/api/v1/networks/${form.item.id}` : "/api/v1/networks", {
          method: form.item ? "PATCH" : "POST",
          body: JSON.stringify(payload)
        }),
      "The network could not be saved."
    );
    if (saved) {
      form.close();
      await reload();
    }
  };

  const remove = async () => {
    if (await run(() => apiFetch(`/api/v1/networks/${removal.item?.id}`, { method: "DELETE" }), "The network could not be deleted.")) {
      removal.close();
      await reload();
    }
  };
  const used = removal.item?.used_by.join(", ") ?? "";

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Networks">
          <Button variant="primary" onClick={() => form.show(null)}>
            New network
          </Button>
        </PanelHead>
        {items ? (
          <DataTable
            section="networks"
            items={items}
            rowKey={(item) => item.id}
            main={(item) => ({
              title: item.name,
              sub: networkSubtitle(item),
              icon: (
                <IconTile>
                  <IconMapPin />
                </IconTile>
              ),
              onClick: () => form.show(item)
            })}
            columns={columns}
            actions={(item) => (
              <RowMenu
                label={`Actions for ${item.name}`}
                entries={[
                  { label: "Edit", icon: <IconPencil />, onSelect: () => form.show(item) },
                  "line",
                  { label: "Delete", icon: <IconTrash />, danger: true, onSelect: () => removal.show(item) }
                ]}
              />
            )}
            empty="Names for addresses, such as Home or Office, to use in limits and rules."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>

      <Drawer
        source={{ section: "networks", id: form.item?.id }}
        open={form.open}
        onClose={form.close}
        title={form.item ? form.item.name : "New network"}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel={form.item ? "Save" : "Create"} />}
      >
        <NetworkForm key={form.item?.id ?? "new"} id={FORM} item={form.item} nodes={nodes} onSubmit={(payload) => void save(payload)} />
      </Drawer>
      <InUseDialog open={removal.open && used !== ""} onClose={removal.close} name={removal.item?.name} usedBy={used} />
      <ConfirmDialog
        open={removal.open && used === ""}
        onClose={removal.close}
        onConfirm={() => void remove()}
        title={`Delete ${removal.item?.name}?`}
        busy={busy}
      />
    </PageStack>
  );
}
