"use client";

import { AppIcon } from "@/components/ui/app-icon";
import { LoadingRows } from "@/components/ui/empty";
import { Switch } from "@/components/ui/field";
import { LoadError } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { throughText, type UserService } from "@/lib/people";
import { fileOf, useSetupFile } from "@/lib/setup-file";
import type { User } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

export function UserServices({ user }: { user: User }) {
  const { data, error, reload } = useResource(() => apiFetch<UserService[]>(`/api/v1/users/${user.id}/services`), "Services could not be loaded.");
  const setup = useSetupFile();
  const { busy, run } = useAction();

  const change = async (service: UserService, allowed: boolean) => {
    await run(
      () => apiFetch(`/api/v1/services/${service.id}/people/${user.id}`, { method: allowed ? "PUT" : "DELETE" }),
      "The access could not be changed."
    );
    await reload();
  };

  return (
    <Panel>
      <PanelHead title="Services" />
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {data ? (
        <DataTable
          items={data}
          section="services"
          rowKey={(service) => service.id}
          main={(service) => ({
            title: service.name,
            sub: throughText(service, user.role),
            icon: <AppIcon hints={[service.name, service.target_url]} />,
            href: `/services/detail?id=${service.id}`
          })}
          columns={[
            {
              key: "direct",
              label: "Direct access",
              width: "110px",
              align: "end",
              render: (service) =>
                service.can_be_direct || service.direct ? (
                  <Switch
                    hideLabel
                    label={`Direct access to ${service.name}`}
                    checked={service.direct}
                    disabled={busy || Boolean(fileOf(setup, "services", service.id))}
                    onChange={(allowed) => void change(service, allowed)}
                  />
                ) : null
            }
          ]}
          empty="No services yet."
        />
      ) : error ? null : (
        <LoadingRows rows={2} />
      )}
    </Panel>
  );
}
