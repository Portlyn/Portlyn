"use client";

import { IconFolders, IconPencil, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { plural } from "@/components/domains/plural";
import { GroupForm, type GroupPayload } from "@/components/services/group-form";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { effectiveSource, policyBesideGroup, sourceOfGroup, whoOf, whoText } from "@/lib/service-access";
import type { Group, Service, ServiceGroup } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";

const FORM = "service-group-form";
const everyone = { access_mode: "authenticated", allowed_roles: [], allowed_groups: [], allowed_service_groups: [] };

function patchService(id: number, changes: Record<string, unknown>) {
  return apiFetch(`/api/v1/services/${id}`, {
    method: "PATCH",
    body: JSON.stringify({ auth_policy: "authenticated", access_method_config: {}, ...changes })
  });
}

export default function ServiceGroupsPage() {
  const { data, error, reload } = useResource(
    () =>
      Promise.all([
        apiFetch<ServiceGroup[]>("/api/v1/service-groups"),
        apiFetch<Service[]>("/api/v1/services"),
        apiFetch<Group[]>("/api/v1/groups")
      ]),
    "The groups could not be loaded."
  );
  const [items, services, groups] = data ?? [null, [], []];
  const form = useLayer<ServiceGroup>();
  const remove = useLayer<ServiceGroup>();
  const [opening, setOpening] = useState<{ payload: GroupPayload; names: string[] } | null>(null);
  const { busy, run } = useAction();

  const groupNames = new Map(groups.map((group) => [group.id, group.name]));
  const inherits = (id: number) => services.find((service) => service.id === id)?.use_group_policy ?? false;

  const save = async ({ group, inherit }: GroupPayload) => {
    const done = await run(async () => {
      const id = form.item?.id;
      await apiFetch(id ? `/api/v1/service-groups/${id}` : "/api/v1/service-groups", {
        method: id ? "PATCH" : "POST",
        body: JSON.stringify(group)
      });
      for (const service of services.filter((item) => inherit.includes(item.id))) {
        await patchService(service.id, { use_group_policy: true, access_policy: policyBesideGroup(service), access_method: "" });
      }
    }, "The group could not be saved.");
    setOpening(null);
    if (done) form.close();
    await reload();
  };

  const submit = (payload: GroupPayload) => {
    const affected = services.filter(
      (service) =>
        payload.group.service_ids.includes(service.id) &&
        (service.use_group_policy || payload.inherit.includes(service.id)) &&
        whoOf(effectiveSource(service)) !== "public"
    );
    if (payload.group.default_access_policy.access_mode === "public" && payload.group.access_method === "session" && affected.length > 0) {
      setOpening({ payload, names: affected.map((service) => service.name) });
    } else {
      void save(payload);
    }
  };

  const heirs = (remove.item?.services ?? []).filter((service) => inherits(service.id));
  const confirmRemove = async () => {
    const done = await run(async () => {
      for (const service of heirs) {
        await patchService(service.id, { use_group_policy: false, access_policy: everyone, access_method: "session" });
      }
      await apiFetch(`/api/v1/service-groups/${remove.item?.id}`, { method: "DELETE" });
    }, "The group could not be deleted.");
    if (done) remove.close();
    await reload();
  };

  const columns: Column<ServiceGroup>[] = [
    {
      key: "services",
      label: "Services",
      width: "minmax(0, 1.4fr)",
      show: "tablet",
      render: (group) => {
        const own = (group.services ?? []).filter((service) => !inherits(service.id)).length;
        return (
          <>
            {(group.services ?? []).map((service) => service.name).join(", ") || <span className="muted">None</span>}
            {own > 0 ? <span className="muted">, {own} with own access</span> : null}
          </>
        );
      }
    },
    { key: "access", label: "Access", width: "minmax(0, 1fr)", render: (group) => (
        <>
          {whoText(sourceOfGroup(group), groupNames)}
          {group.access_rules?.length ? <span className="muted">, {plural(group.access_rules.length, "rule")}</span> : null}
        </>
      )
    }
  ];

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Service groups">
          <Button variant="primary" onClick={() => form.show(null)}>
            New group
          </Button>
        </PanelHead>
        {items ? (
          <DataTable
            section="service_groups"
            items={items}
            rowKey={(group) => group.id}
            main={(group) => ({
              title: group.name,
              sub: group.description || undefined,
              icon: (
                <IconTile>
                  <IconFolders />
                </IconTile>
              ),
              onClick: () => form.show(group)
            })}
            columns={columns}
            actions={(group) => (
              <RowMenu
                label={`Actions for ${group.name}`}
                entries={[
                  { label: "Edit", icon: <IconPencil />, onSelect: () => form.show(group) },
                  "line",
                  { label: "Delete", icon: <IconTrash />, danger: true, onSelect: () => remove.show(group) }
                ]}
              />
            )}
            empty="A group gives several services the same access."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>

      <Drawer
        open={form.open}
        onClose={form.close}
        title={form.item ? form.item.name : "New group"}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel={form.item ? "Save" : "Create"} />}
        source={{ section: "service_groups", id: form.item?.id }}
      >
        <GroupForm key={form.item?.id ?? "new"} id={FORM} group={form.item} services={services} groups={groups} onSubmit={submit} />
      </Drawer>

      <ConfirmDialog
        open={opening !== null}
        onClose={() => setOpening(null)}
        onConfirm={() => opening && void save(opening.payload)}
        title="Make public?"
        confirmLabel="Make public"
        busy={busy}
      >
        <p>Anyone can then open {opening?.names.join(", ")} without signing in.</p>
      </ConfirmDialog>
      <ConfirmDialog
        open={remove.open}
        onClose={remove.close}
        onConfirm={() => void confirmRemove()}
        title={`Delete ${remove.item?.name}?`}
        busy={busy}
      >
        {heirs.length > 0 ? (
          <p>{heirs.map((service) => service.name).join(", ")} can then be opened by everyone with an account.</p>
        ) : null}
      </ConfirmDialog>
    </PageStack>
  );
}
