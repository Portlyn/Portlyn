"use client";

import { AppIcon } from "@/components/ui/app-icon";
import { LoadingRows } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { serviceHostname, servicePublicURL } from "@/lib/service-host";
import type { Service } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

/** Goes through the sign-in page of the service, which takes the session over to its host. */
function openService(service: Service) {
  const params = new URLSearchParams({ serviceId: String(service.id) });
  const url = servicePublicURL(service);
  if (url) {
    params.set("returnTo", url);
  }
  window.open(`/route-login?${params}`, "_blank", "noopener,noreferrer");
}

export function ViewerServices() {
  const { data, error, reload } = useResource(() => apiFetch<Service[]>("/api/v1/services"), "Your apps could not be loaded.");
  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Your apps" />
        {data ? (
          <DataTable
            items={data}
            rowKey={(service) => service.id}
            main={(service) => ({
              title: service.name,
              sub: serviceHostname(service),
              icon: <AppIcon hints={[service.name, serviceHostname(service)]} />,
              onClick: () => openService(service)
            })}
            columns={[]}
            empty="Nothing is shared with you yet."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>
    </PageStack>
  );
}
