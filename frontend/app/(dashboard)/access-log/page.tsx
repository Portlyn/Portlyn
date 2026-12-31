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
import { apiFetch } from "@/lib/api";
import { countryOptions } from "@/lib/countries";
import type { AccessLogEntry, Service } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

export default function RequestsPage() {
  return (
    <Suspense>
      <Requests />
    </Suspense>
  );
}

function Requests() {
  const params = useSearchParams();
  const [filters, setFilters] = useState({ ...noFilters, service: params.get("service"), outcome: params.get("outcome") });
  const [live, setLive] = useState(true);
  const [selected, setSelected] = useState<AccessLogEntry | null>(null);
  const { data, error, reload, loadOlder, loadingOlder } = useRequests(useSettled(filters), live);
  const services = useResource(() => apiFetch<Service[]>("/api/v1/services"), "Services could not be loaded.");
  const update = (next: Partial<typeof filters>) => setFilters((current) => ({ ...current, ...next }));

  const placed = filters.countries.length + filters.operators.length > 0;
  const extra = [filters.service, filters.host.trim(), filters.ip.trim(), filters.countries.length, filters.operators.length].filter(Boolean).length;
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
          <FilterButton active={extra} onReset={() => update({ service: null, host: "", ip: "", countries: [], operators: [] })}>
            <Select
              label="Service"
              clearLabel="All services"
              value={filters.service}
              options={(services.data ?? []).map((service) => ({ value: String(service.id), label: service.name }))}
              onChange={(service) => update({ service })}
            />
            <TextField label="Host" placeholder="photos.example.com" value={filters.host} onChange={(host) => update({ host })} />
            <TextField label="Client address" placeholder="192.168.1." value={filters.ip} onChange={(ip) => update({ ip })} />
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
        </PanelHead>
        {data ? (
          <>
            <RequestChart entries={data.items} complete={!data.more} />
            <LogList
              items={data.items}
              rowKey={entryKey}
              time={(entry) => entry.time}
              columns={columnsFor(data.items)}
              selected={selected}
              onSelect={setSelected}
              detail={requestDetail}
              empty={
                !data.enabled
                  ? "The request log is turned off."
                  : filtered
                    ? "No request matches."
                    : "No requests since the last restart."
              }
            />
            {data.more ? (
              <PanelFoot>
                <span>{data.items.length} loaded</span>
                <Button busy={loadingOlder} onClick={() => void loadOlder()}>
                  Load older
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
