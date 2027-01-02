"use client";

import { IconExternalLink, IconPlayerPause, IconPlayerPlay, IconTrash } from "@tabler/icons-react";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";

import { FoundContainers } from "@/components/services/found-containers";
import { LabelledName } from "@/components/services/labelled-name";
import { NewServiceForm } from "@/components/services/new-service-form";
import { answerProblem, serviceState, splitTarget } from "@/components/services/service-state";
import { useContainers } from "@/components/services/use-containers";
import { AppIcon } from "@/components/ui/app-icon";
import { Button, LinkButton } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { Empty, LoadingRows } from "@/components/ui/empty";
import { SearchInput } from "@/components/ui/field";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { type Container, containerKey } from "@/lib/containers";
import { effectiveSource, whoText } from "@/lib/service-access";
import { serviceHostname, servicePublicURL } from "@/lib/service-host";
import type { Domain, Group, Node, Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";

const FORM = "new-service-form";

export default function ServicesPage() {
  const router = useRouter();
  const { data, error, reload } = useResource(
    () =>
      Promise.all([
        apiFetch<Service[]>("/api/v1/services"),
        apiFetch<Domain[]>("/api/v1/domains"),
        apiFetch<Node[]>("/api/v1/nodes"),
        apiFetch<Group[]>("/api/v1/groups")
      ]),
    "Services could not be loaded.",
    20_000
  );
  const [services, domains, nodes, groups] = data ?? [null, [], [], []];
  const [search, setSearch] = useState("");
  const create = useLayer<Container>();
  const containers = useContainers();
  const remove = useLayer<Service>();
  const { busy, run } = useAction();

  // The first steps link here with ?new.
  const followed = useRef(false);
  const ready = domains.length > 0;
  useEffect(() => {
    if (!ready || followed.current) return;
    followed.current = true;
    if (new URLSearchParams(window.location.search).has("new")) {
      create.show(null);
      window.history.replaceState(null, "", window.location.pathname);
    }
  });

  const nodeNames = new Map(nodes.map((node) => [node.id, node.name]));
  const groupNames = new Map(groups.map((group) => [group.id, group.name]));
  const serverName = (nodeID?: number | null) => (nodeID ? (nodeNames.get(nodeID) ?? "Unknown node") : "This server");
  const place = (service: Service) => serverName(service.node_id);
  const byLabel = new Map(containers.list.services.filter((item) => item.by_label).map((item) => [item.service_id, item]));
  const access = (service: Service) => {
    const networks = service.ip_allowlist?.length ?? 0;
    return `${whoText(effectiveSource(service), groupNames)}${networks ? `, ${networks} ${networks === 1 ? "network" : "networks"}` : ""}`;
  };
  const term = search.trim().toLowerCase();
  const shown = services?.filter((service) =>
    [service.name, serviceHostname(service), service.target_url, place(service), access(service)].some((text) => text.toLowerCase().includes(term))
  );

  const columns: Column<Service>[] = [
    {
      key: "place",
      label: "Runs on",
      width: "minmax(0, 1.2fr)",
      show: "desktop",
      render: (service) => {
        const target = splitTarget(service.target_url);
        if (service.delivery?.redirect) return <span className="muted">Redirect to {target.host}</span>;
        return (
          <>
            {place(service)}
            <span className="muted">
              , {target.host}
              {target.port ? `:${target.port}` : ""}
              {service.targets && service.targets.length > 1 ? `, ${service.targets.length - 1} more` : ""}
            </span>
          </>
        );
      }
    },
    { key: "access", label: "Access", width: "minmax(0, 1fr)", show: "tablet", render: access },
    {
      key: "status",
      label: "Status",
      width: "150px",
      render: (service) => {
        const state = serviceState(service);
        const problem = byLabel.get(service.id)?.problem || (state.tone === "bad" ? answerProblem(service.service_status_error) : undefined);
        return (
          <Status tone={state.tone} title={problem}>
            {state.label}
          </Status>
        );
      }
    }
  ];

  const add = async (payload: Record<string, unknown>) => {
    await run(async () => {
      const created = await apiFetch<Service>("/api/v1/services", { method: "POST", body: JSON.stringify(payload) });
      create.close();
      router.push(`/services/detail?id=${created.id}`);
    }, "The service could not be created.");
  };

  const toggle = async (service: Service) => {
    await run(
      () => apiFetch(`/api/v1/services/${service.id}`, { method: "PATCH", body: JSON.stringify({ enabled: !service.enabled }) }),
      "The service could not be changed."
    );
    await reload();
  };

  const confirmRemove = async () => {
    if (await run(() => apiFetch(`/api/v1/services/${remove.item?.id}`, { method: "DELETE" }), "The service could not be deleted.")) {
      remove.close();
      await reload();
    }
  };

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Services">
          {services?.length ? <SearchInput value={search} onChange={setSearch} label="Search services" /> : null}
          {domains.length > 0 ? (
            <Button variant="primary" onClick={() => create.show(null)}>
              New service
            </Button>
          ) : null}
        </PanelHead>
        {!shown ? (
          error ? null : (
            <LoadingRows rows={6} />
          )
        ) : domains.length === 0 ? (
          <Empty title="Add a domain first">
            Services get an address under your own domain.
            <LinkButton href="/domains?new" variant="primary">
              Add domain
            </LinkButton>
          </Empty>
        ) : (
          <DataTable
            section="services"
            items={shown}
            rowKey={(service) => service.id}
            main={(service) => ({
              title: byLabel.has(service.id) ? <LabelledName>{service.name}</LabelledName> : service.name,
              sub: `${serviceHostname(service)}${service.path === "/" ? "" : service.path}`,
              icon: <AppIcon kind={service.kind} hints={[service.name, serviceHostname(service)]} />,
              href: `/services/detail?id=${service.id}`
            })}
            columns={columns}
            actions={(service) => {
              const url = servicePublicURL(service);
              return (
                <RowMenu
                  label={`Actions for ${service.name}`}
                  entries={[
                    url ? { label: "Open", icon: <IconExternalLink />, href: url, external: true } : null,
                    {
                      label: service.enabled ? "Pause" : "Resume",
                      icon: service.enabled ? <IconPlayerPause /> : <IconPlayerPlay />,
                      onSelect: () => void toggle(service)
                    },
                    "line",
                    { label: "Delete", icon: <IconTrash />, danger: true, onSelect: () => remove.show(service) }
                  ]}
                />
              );
            }}
            empty={term ? "No service matches." : "No services yet."}
          />
        )}
      </Panel>
      {domains.length > 0 ? <FoundContainers containers={containers} serverName={serverName} onPublish={create.show} /> : null}

      <Drawer
        open={create.open}
        onClose={create.close}
        title="New service"
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={create.close} submitLabel="Create" />}
      >
        <NewServiceForm
          key={create.item ? containerKey(create.item) : "new"}
          id={FORM}
          domains={domains}
          nodes={nodes}
          groups={groups}
          containers={containers.list.containers}
          start={create.item}
          onSubmit={(payload) => void add(payload)}
        />
      </Drawer>

      <ConfirmDialog
        open={remove.open}
        onClose={remove.close}
        onConfirm={() => void confirmRemove()}
        title={`Delete ${remove.item?.name}?`}
        busy={busy}
      >
        <p>{remove.item ? `${serviceHostname(remove.item)} stops working right away.` : null}</p>
      </ConfirmDialog>
    </PageStack>
  );
}
