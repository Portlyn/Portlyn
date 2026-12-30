"use client";

import { useMemo, useState } from "react";

import { AuditDetail } from "@/components/audit/audit-detail";
import {
  type AuditNames,
  auditTone,
  describeAction,
  describeActor,
  describeSubject,
  resourceOptions
} from "@/components/audit/audit-events";
import { auditQuery, noFilters } from "@/components/audit/audit-search";
import { ChainCheck } from "@/components/audit/chain-check";
import { FilterButton } from "@/components/logs/filter-button";
import { type LogColumn, LogList } from "@/components/logs/log-list";
import styles from "@/components/logs/logs.module.css";
import { useQuery } from "@/components/logs/use-query";
import { useSettled } from "@/components/logs/use-settled";
import { Button } from "@/components/ui/button";
import { LoadingRows } from "@/components/ui/empty";
import { FieldRow, SearchInput, TextField } from "@/components/ui/field";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelFoot, PanelHead } from "@/components/ui/panel";
import { Select } from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import type { AuditLog, AuditLogListResponse, Node, Service, User } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

const PAGE_SIZE = 50;
const methods = ["GET", "POST", "PATCH", "PUT", "DELETE"].map((value) => ({ value, label: value }));

const columnsFor = (names: AuditNames): LogColumn<AuditLog>[] => [
  {
    key: "event",
    width: "minmax(0, 1fr)",
    tone: auditTone,
    render: (item) => (
      <span className={styles.address}>
        <span className={styles.lead}>{describeAction(item)}</span>
        <span className={styles.quiet}>{describeSubject(item, names)}</span>
      </span>
    )
  },
  { key: "user", width: "28ch", roomy: true, quiet: true, render: (item) => describeActor(item, names) },
  { key: "client", width: "15ch", roomy: true, quiet: true, render: (item) => item.remote_addr }
];

export default function AuditPage() {
  const [filters, setFilters] = useState(noFilters);
  const [offset, setOffset] = useState(0);
  const [selected, setSelected] = useState<AuditLog | null>(null);
  const known = useResource(
    () =>
      Promise.all([apiFetch<User[]>("/api/v1/users"), apiFetch<Service[]>("/api/v1/services"), apiFetch<Node[]>("/api/v1/nodes")]),
    "Names could not be loaded."
  );
  const names = useMemo((): AuditNames => {
    if (!known.data) return {};
    const [users, services, nodes] = known.data;
    return {
      user: new Map(users.map((user) => [user.id, user.email])),
      service: new Map(services.map((service) => [service.id, service.name])),
      node: new Map(nodes.map((node) => [node.id, node.name]))
    };
  }, [known.data]);
  const columns = useMemo(() => columnsFor(names), [names]);

  const query = auditQuery(useSettled(filters), names.user ?? new Map(), offset, PAGE_SIZE);
  const { data, error, reload } = useQuery<AuditLogListResponse>(`/api/v1/audit-logs?${query}`, "The audit log could not be loaded.");

  const update = (next: Partial<typeof filters>) => {
    setFilters((current) => ({ ...current, ...next }));
    setOffset(0);
  };
  const extra = [filters.from, filters.to, filters.user, filters.method].filter(Boolean).length;
  const end = data ? data.offset + data.items.length : 0;

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel className={styles.sheet}>
        <PanelHead title="Audit">
          <div className={styles.search}>
            <SearchInput
              label="Search the audit log"
              placeholder="Action, email, host or status"
              value={filters.search}
              onChange={(search) => update({ search })}
            />
            <Select
              bare
              label="Concerns"
              clearLabel="Everything"
              value={filters.resource}
              options={resourceOptions}
              onChange={(resource) => update({ resource })}
            />
          </div>
          <FilterButton active={extra} onReset={() => update({ from: "", to: "", user: null, method: null })}>
            <FieldRow>
              <TextField type="date" label="From" value={filters.from} max={filters.to} onChange={(from) => update({ from })} />
              <TextField type="date" label="To" value={filters.to} min={filters.from} onChange={(to) => update({ to })} />
            </FieldRow>
            <Select
              label="User"
              clearLabel="All users"
              value={filters.user}
              options={(known.data?.[0] ?? []).map((user) => ({ value: String(user.id), label: user.email }))}
              onChange={(user) => update({ user })}
            />
            <Select
              label="Method"
              clearLabel="Any method"
              value={filters.method}
              options={methods}
              onChange={(method) => update({ method })}
            />
          </FilterButton>
          <ChainCheck />
        </PanelHead>
        {data ? (
          <>
            <LogList
              items={data.items}
              rowKey={(item) => String(item.id)}
              time={(item) => item.timestamp}
              timeOnPhone
              columns={columns}
              selected={selected}
              onSelect={setSelected}
              detail={(item) => ({ title: describeAction(item), body: <AuditDetail item={item} names={names} /> })}
              empty="No entry matches."
            />
            {data.total > 0 ? (
              <PanelFoot>
                <span>
                  {data.offset + 1} to {end} of {data.total}
                </span>
                <div className={styles.pager}>
                  <Button disabled={offset === 0} onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}>
                    Previous
                  </Button>
                  <Button disabled={end >= data.total} onClick={() => setOffset(offset + PAGE_SIZE)}>
                    Next
                  </Button>
                </div>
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
