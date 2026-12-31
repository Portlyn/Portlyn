"use client";

import { useRouter, useSearchParams } from "next/navigation";
import { type ReactNode, Suspense, useEffect, useState } from "react";

import { AccessForm } from "@/components/services/access-form";
import { AccessPanel } from "@/components/services/access-panel";
import { CertificatePanel } from "@/components/services/certificate-panel";
import { ContainerNote } from "@/components/services/container-note";
import { AddressForm, TargetForm } from "@/components/services/edit-forms";
import { ExposurePanel } from "@/components/services/exposure-panel";
import { HealthForm } from "@/components/services/health-form";
import { KeysPanel } from "@/components/services/keys-panel";
import { MaintenanceForm, MaintenanceNotice } from "@/components/services/maintenance-form";
import { MoreForm } from "@/components/services/more-form";
import { MorePanel } from "@/components/services/more-panel";
import { RedirectForm, RedirectPanel } from "@/components/services/redirect-fields";
import { RecentRequests } from "@/components/services/recent-requests";
import { RulesForm } from "@/components/services/rules-form";
import { RulesPanel } from "@/components/services/rules-panel";
import { isTerminal, serviceState } from "@/components/services/service-state";
import { ServiceTitle } from "@/components/services/service-title";
import { SharingPanels } from "@/components/services/sharing-panels";
import { TargetPanel } from "@/components/services/target-panel";
import { targetsOf } from "@/components/services/targets";
import { TerminalPanel } from "@/components/services/terminal-panel";
import { UptimePanel } from "@/components/services/uptime-panel";
import { useContainerOf } from "@/components/services/use-containers";
import { Crumbs } from "@/components/shell/crumbs";
import { FromFile } from "@/components/setup-file/from-file";
import { TrafficPanel } from "@/components/traffic/traffic-panel";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingPage } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { Columns } from "@/components/ui/panel";
import { toast } from "@/components/ui/toast";
import { apiFetch } from "@/lib/api";
import { deliveryOf } from "@/lib/service-delivery";
import { isWildcardHost, serviceHostname } from "@/lib/service-host";
import type { Domain, ExposureReport, Group, Node, Service, ServiceTarget, WakeAnswer } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";

const FORM = "service-form";

type Layer = "address" | "access" | "rules" | "target" | "health" | "maintenance" | "more" | "share" | "delete";

const titles: Partial<Record<Layer, string>> = {
  address: "Name and address",
  access: "Access",
  rules: "Rules",
  target: "Target",
  health: "Health check",
  maintenance: "Maintenance",
  more: "Options"
};

function ServiceDetail({ id }: { id: number }) {
  const router = useRouter();
  const [waiting, setWaiting] = useState(true);
  const service = useResource(() => apiFetch<Service>(`/api/v1/services/${id}`), "The service could not be loaded.", waiting ? 3_000 : 15_000);
  useEffect(() => {
    if (service.data) setWaiting(serviceState(service.data).tone === "wait");
  }, [service.data]);
  const around = useResource(
    () =>
      Promise.all([
        apiFetch<Domain[]>("/api/v1/domains"),
        apiFetch<Node[]>("/api/v1/nodes"),
        apiFetch<Group[]>("/api/v1/groups"),
        apiFetch<ExposureReport[]>("/api/v1/exposure-reports")
      ]),
    "Some details could not be loaded."
  );
  const { container, reload: reloadContainer } = useContainerOf(id);
  const labelled = container?.by_label ? container : null;
  const layer = useLayer<Layer>();
  const [target, setTarget] = useState<ServiceTarget | null>(null);
  const { busy, run } = useAction();

  if (!service.data || !around.data) {
    const error = service.error ?? around.error;
    return error ? (
      <>
        <Crumbs href="/services" label="Services">
          Not available
        </Crumbs>
        <LoadError message={error} onRetry={() => void Promise.all([service.reload(), around.reload()])} />
      </>
    ) : (
      <LoadingPage />
    );
  }

  const item = service.data;
  const [domains, nodes, groups, reports] = around.data;
  const redirect = Boolean(deliveryOf(item).redirect);
  const terminal = isTerminal(item.kind);
  const shows = (name: Layer) => layer.open && layer.item === name;

  const save = async (payload: Record<string, unknown>) => {
    const done = await run(async () => {
      await apiFetch(`/api/v1/services/${id}`, { method: "PATCH", body: JSON.stringify(payload) });
    }, "The service could not be saved.");
    if (done) {
      layer.close();
      await Promise.all([service.reload(), reloadContainer()]);
    }
  };

  const apply = async () => {
    if (await run(() => apiFetch(`/api/v1/services/${id}/redeploy`, { method: "POST" }), "The service could not be applied again.")) {
      toast.success("Applied again.");
      await service.reload();
    }
  };

  const wake = async (next: ServiceTarget) => {
    await run(async () => {
      const answer = await apiFetch<WakeAnswer>(`/api/v1/services/${id}/targets/${next.id}/wake`, { method: "POST" });
      if (answer.same_network) toast.success("Wake-up packet sent.");
      else toast.error(null, "Neither this server nor a node is in the network of that machine.");
    }, "The machine could not be woken.");
    await service.reload();
  };

  const remove = async () => {
    if (await run(() => apiFetch(`/api/v1/services/${id}`, { method: "DELETE" }), "The service could not be deleted.")) {
      router.replace("/services");
    }
  };

  const forms: Partial<Record<Layer, ReactNode>> = {
    address: <AddressForm id={FORM} service={item} domains={domains} locked={labelled !== null} onSubmit={(payload) => void save(payload)} />,
    access: <AccessForm id={FORM} service={item} groups={groups} onSubmit={(payload) => void save(payload)} />,
    rules: <RulesForm id={FORM} rules={item.access_rules ?? []} onSubmit={(rules) => void save({ access_rules: rules })} />,
    target: redirect ? (
      <RedirectForm id={FORM} service={item} onSubmit={(payload) => void save(payload)} />
    ) : (
      <TargetForm
        id={FORM}
        service={item}
        target={target}
        nodes={nodes}
        locked={labelled !== null && target !== null && target.id === targetsOf(item)[0].id}
        onSubmit={(payload) => void save(payload)}
      />
    ),
    health: <HealthForm id={FORM} service={item} onSubmit={(payload) => void save(payload)} />,
    maintenance: <MaintenanceForm id={FORM} service={item} onSubmit={(maintenance) => void save({ delivery: { maintenance } })} />,
    more: <MoreForm id={FORM} service={item} onSubmit={(payload) => void save(payload)} />
  };
  const form = layer.item ? forms[layer.item] : undefined;

  return (
    <>
      <Crumbs href="/services" label="Services">
        {item.name}
      </Crumbs>
      <Columns
        aside={
          <>
            {redirect ? (
              <RedirectPanel service={item} onEdit={() => layer.show("target")} />
            ) : (
              <TargetPanel
                service={item}
                nodes={nodes}
                locked={labelled !== null}
                onEdit={(next) => {
                  setTarget(next);
                  layer.show("target");
                }}
                onCheck={() => layer.show("health")}
                onSave={(payload) => void save(payload)}
                onWake={(next) => void wake(next)}
              />
            )}
            <CertificatePanel service={item} />
            {redirect || isWildcardHost(serviceHostname(item)) ? null : (
              <ExposurePanel service={item} report={reports.find((report) => report.service_id === item.id)} onChecked={around.reload} />
            )}
            {redirect || terminal ? null : <MorePanel service={item} onEdit={() => layer.show("more")} />}
          </>
        }
      >
        {service.error ? <LoadError message={service.error} onRetry={service.reload} /> : null}
        <MaintenanceNotice service={item} busy={busy} onEnd={() => void save({ delivery: { maintenance: { on: false } } })} />
        <FromFile section="services" id={id} />
        <ServiceTitle
          service={item}
          onEdit={labelled?.fixed.includes("name") ? undefined : () => layer.show("address")}
          onShare={() => layer.show("share")}
          onToggle={() => void save({ enabled: !item.enabled })}
          onMaintenance={() => layer.show("maintenance")}
          onApply={() => void apply()}
          onDelete={() => layer.show("delete")}
        />
        <ContainerNote link={container} onKeepPaused={() => void save({ enabled: false })} />
        {terminal ? <TerminalPanel service={item} /> : null}
        <AccessPanel service={item} groupNames={new Map(groups.map((group) => [group.id, group.name]))} onEdit={labelled?.fixed.includes("access") ? undefined : () => layer.show("access")} onAddRule={() => layer.show("rules")} />
        <RulesPanel service={item} onEdit={() => layer.show("rules")} />
        <SharingPanels service={item} open={shows("share")} onClose={layer.close} />
        {terminal ? null : <KeysPanel service={item} busy={busy} onRules={(rules) => void save({ access_rules: rules })} />}
        {redirect || item.kind === "vnc" ? null : <UptimePanel serviceID={item.id} />}
        <TrafficPanel serviceID={item.id} />
        <RecentRequests serviceID={item.id} />
      </Columns>

      <Drawer
        open={layer.open && form !== undefined}
        onClose={layer.close}
        title={layer.item === "target" && redirect ? "Redirect" : layer.item ? titles[layer.item] : ""}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={layer.close} />}
        source={{ section: "services", id }}
      >
        {form}
      </Drawer>
      <ConfirmDialog open={shows("delete")} onClose={layer.close} onConfirm={() => void remove()} title={`Delete ${item.name}?`} busy={busy}>
        <p>{serviceHostname(item)} stops working right away.</p>
      </ConfirmDialog>
    </>
  );
}

function FromAddress() {
  const id = Number(useSearchParams().get("id"));
  return <ServiceDetail key={id} id={id} />;
}

export default function ServiceDetailPage() {
  return (
    <Suspense fallback={<LoadingPage />}>
      <FromAddress />
    </Suspense>
  );
}
