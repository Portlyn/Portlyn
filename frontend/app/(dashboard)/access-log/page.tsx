"use client";

import { useSearchParams } from "next/navigation";
import { Suspense, useState } from "react";

import { OperatorField } from "@/components/access/operator-field";
import { FilterButton } from "@/components/logs/filter-button";
import { LogList } from "@/components/logs/log-list";
import styles from "@/components/logs/logs.module.css";
import { RequestChart } from "@/components/logs/request-chart";
import { columnsFor, requestDetail } from "@/components/logs/request-columns";
import { outcomeOptions } from "@/components/logs/request-result";
import { entryKey, noFilters } from "@/components/logs/request-search";
import { useRequests } from "@/components/logs/use-requests";
import { useSettled } from "@/components/logs/use-settled";
import { Button } from "@/components/ui/button";
import { LoadingRows } from "@/components/ui/empty";
import { SearchInput, Switch, TextField } from "@/components/ui/field";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelFoot, PanelHead } from "@/components/ui/panel";
import { MultiSelect, Select } from "@/components/ui/select";
import { apiDownload, apiFetch } from "@/lib/api";
import { countryOptions } from "@/lib/countries";
import { formatDateTime } from "@/lib/format";
import type { AccessLogEntry, MeshClient, Service, User } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const methodOptions = ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"].map((method) => ({ value: method, label: method }));

export default function RequestsPage() {
  return (
    <Suspense>
      <Requests />
    </Suspense>
  );
}

function Requests() {
  const params = useSearchParams();
  const [filters, setFilters] = useState({
    ...noFilters,
    search: params.get("q") ?? "",
    ip: params.get("ip") ?? "",
    service: params.get("service"),
    outcome: params.get("outcome")
  });
  const [live, setLive] = useState(true);
  const [selected, setSelected] = useState<AccessLogEntry | null>(null);
  const { data, error, reload, loadOlder, loadingOlder, query } = useRequests(useSettled(filters), live);
  const known = useResource(
    () =>
      Promise.all([
        apiFetch<Service[]>("/api/v1/services"),
        apiFetch<User[]>("/api/v1/users"),
        apiFetch<MeshClient[]>("/api/v1/clients")
      ]),
    "The filters could not be loaded."
  );
  const [services, users, devices] = known.data ?? [[], [], []];
  const { busy, run } = useAction();
  const save = () =>
    run(() => apiDownload(`/api/v1/access-logs/export?${query}`, {}, "requests.csv"), "The requests could not be exported.");
  const update = (next: Partial<typeof filters>) => setFilters((current) => ({ ...current, ...next }));

  const placed = filters.countries.length + filters.operators.length > 0;
  const extra = [
    filters.service,
    filters.method,
    filters.user,
    filters.device,
    filters.host.trim(),
    filters.ip.trim(),
    filters.until,
    filters.countries.length,
    filters.operators.length
  ].filter(Boolean).length;
  const filtered = extra > 0 || filters.search.trim() !== "" || filters.outcome !== null;

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={() => void reload()} /> : null}
      <Panel className={styles.sheet}>
        <PanelHead title="Requests">
          <Switch label="Live" checked={live} onChange={setLive} />
          <div className={styles.search}>
            <SearchInput
              label="Search requests"
              placeholder="Host, path, user or 4xx"
              value={filters.search}
              onChange={(search) => update({ search })}
            />
            <Select
              bare
              label="Result"
              clearLabel="All results"
              value={filters.outcome}
              options={outcomeOptions}
              onChange={(outcome) => update({ outcome })}
            />
          </div>
          <FilterButton active={extra} onReset={() => setFilters(({ search, outcome }) => ({ ...noFilters, search, outcome }))}>
            <Select
              label="Service"
              clearLabel="All services"
              value={filters.service}
              options={services.map((service) => ({ value: String(service.id), label: service.name }))}
              onChange={(service) => update({ service })}
            />
            <Select
              label="Method"
              clearLabel="All methods"
              value={filters.method}
              options={methodOptions}
              onChange={(method) => update({ method })}
            />
            <Select
              label="User"
              clearLabel="All users"
              value={filters.user}
              options={users.map((user) => ({ value: String(user.id), label: user.email }))}
              onChange={(user) => update({ user })}
            />
            {devices.length > 0 ? (
              <Select
                label="Device"
                clearLabel="All devices"
                value={filters.device}
                options={devices.map((device) => ({ value: String(device.id), label: device.name }))}
                onChange={(device) => update({ device })}
              />
            ) : null}
            <TextField label="Host" placeholder="photos.example.com" value={filters.host} onChange={(host) => update({ host })} />
            <TextField label="Client address" placeholder="192.168.1." value={filters.ip} onChange={(ip) => update({ ip })} />
            <TextField label="Until" type="datetime-local" value={filters.until} onChange={(until) => update({ until })} />
            {placed || data?.items.some((entry) => entry.country) ? (
              <>
                <MultiSelect
                  label="Countries"
                  placeholder="Any"
                  options={countryOptions}
                  values={filters.countries}
                  onChange={(countries) => update({ countries })}
                />
                <OperatorField
                  label="Network operators"
                  placeholder="Any"
                  values={filters.operators}
                  onChange={(operators) => update({ operators })}
                />
              </>
            ) : null}
          </FilterButton>
          <Button busy={busy} disabled={!data?.items.length} onClick={() => void save()}>
            Export
          </Button>
        </PanelHead>
        {data ? (
          <>
            <RequestChart entries={data.items} complete={!data.next} />
            <LogList
              items={data.items}
              rowKey={entryKey}
              time={(entry) => entry.time}
              columns={columnsFor(data.items)}
              selected={selected}
              onSelect={setSelected}
              detail={requestDetail}
              empty={
                data.next
                  ? `No request matches since ${formatDateTime(data.reached)}.`
                  : filtered
                    ? "No request matches."
                    : data.enabled
                      ? "No requests yet."
                      : "The request log is turned off."
              }
            />
            {data.next ? (
              <PanelFoot>
                <span>{data.items.length > 0 ? `${data.items.length} loaded` : ""}</span>
                <Button busy={loadingOlder} onClick={() => void loadOlder()}>
                  {data.items.length > 0 ? "Load older" : "Search further back"}
                </Button>
              </PanelFoot>
            ) : null}
          </>
        ) : error ? null : (
          <LoadingRows rows={8} />
        )}
      </Panel>
    </PageStack>
  );
}
