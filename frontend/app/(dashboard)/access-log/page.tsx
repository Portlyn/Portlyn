"use client";

import { useState } from "react";

import { FilterButton } from "@/components/logs/filter-button";
import { formatClock, formatDuration, statusTone } from "@/components/logs/format";
import { type LogColumn, LogList } from "@/components/logs/log-list";
import styles from "@/components/logs/logs.module.css";
import { RequestChart } from "@/components/logs/request-chart";
import { RequestDetail } from "@/components/logs/request-detail";
import { outcomeOptions } from "@/components/logs/request-result";
import { entryKey, noFilters } from "@/components/logs/request-search";
import { useRequests } from "@/components/logs/use-requests";
import { useSettled } from "@/components/logs/use-settled";
import { Button } from "@/components/ui/button";
import { LoadingRows } from "@/components/ui/empty";
import { SearchInput, Switch, TextField } from "@/components/ui/field";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelFoot, PanelHead } from "@/components/ui/panel";
import { Select } from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import type { AccessLogEntry, Service } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

const columns: LogColumn<AccessLogEntry>[] = [
  { key: "status", width: "3ch", tone: (entry) => statusTone(entry.status), render: (entry) => entry.status },
  { key: "method", width: "7ch", quiet: true, render: (entry) => entry.method },
  {
    key: "address",
    width: "minmax(0, 1fr)",
    render: (entry) => (
      <span className={styles.address}>
        <span className={styles.quiet}>{entry.host}</span>
        <span>{entry.path}</span>
      </span>
    )
  },
  { key: "client", width: "15ch", roomy: true, quiet: true, render: (entry) => entry.remote_addr },
  { key: "duration", width: "7ch", align: "end", quiet: true, render: (entry) => formatDuration(entry.latency_ms) }
];

export default function RequestsPage() {
  const [filters, setFilters] = useState(noFilters);
  const [live, setLive] = useState(true);
  const [selected, setSelected] = useState<AccessLogEntry | null>(null);
  const { data, error, reload, loadOlder, loadingOlder } = useRequests(useSettled(filters), live);
  const services = useResource(() => apiFetch<Service[]>("/api/v1/services"), "Services could not be loaded.");
  const update = (next: Partial<typeof filters>) => setFilters((current) => ({ ...current, ...next }));

  const extra = [filters.service, filters.host.trim(), filters.ip.trim()].filter(Boolean).length;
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
          <FilterButton active={extra} onReset={() => update({ service: null, host: "", ip: "" })}>
            <Select
              label="Service"
              clearLabel="All services"
              value={filters.service}
              options={(services.data ?? []).map((service) => ({ value: String(service.id), label: service.name }))}
              onChange={(service) => update({ service })}
            />
            <TextField label="Host" placeholder="photos.example.com" value={filters.host} onChange={(host) => update({ host })} />
            <TextField label="Client address" placeholder="192.168.1." value={filters.ip} onChange={(ip) => update({ ip })} />
          </FilterButton>
        </PanelHead>
        {data ? (
          <>
            <RequestChart entries={data.items} complete={!data.more} />
            <LogList
              items={data.items}
              rowKey={entryKey}
              time={(entry) => entry.time}
              columns={columns}
              selected={selected}
              onSelect={setSelected}
              detail={(entry) => ({
                title: `${entry.status} at ${formatClock(entry.time)}`,
                body: <RequestDetail entry={entry} />
              })}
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
