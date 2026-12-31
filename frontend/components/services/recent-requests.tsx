"use client";

import { useState } from "react";

import { LogList } from "@/components/logs/log-list";
import { columnsFor, requestDetail } from "@/components/logs/request-columns";
import { entryKey } from "@/components/logs/request-search";
import { LinkButton } from "@/components/ui/button";
import { LoadingRows } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { apiFetch } from "@/lib/api";
import type { AccessLogEntry } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

export function RecentRequests({ serviceID }: { serviceID: number }) {
  const { data, error, reload } = useResource(
    () => apiFetch<{ items: AccessLogEntry[]; enabled: boolean }>(`/api/v1/access-logs?service_id=${serviceID}&limit=10`),
    "The requests could not be loaded.",
    10_000
  );
  const [selected, setSelected] = useState<AccessLogEntry | null>(null);
  return (
    <Panel>
      <PanelHead title="Recent requests">
        <LinkButton href={`/access-log?service=${serviceID}`}>All requests</LinkButton>
      </PanelHead>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {data ? (
        <LogList
          items={data.items}
          rowKey={entryKey}
          time={(entry) => entry.time}
          columns={columnsFor(data.items)}
          selected={selected}
          onSelect={setSelected}
          detail={requestDetail}
          stacked
          empty={data.enabled ? "No requests since the last restart." : "The request log is turned off."}
        />
      ) : error ? null : (
        <LoadingRows />
      )}
    </Panel>
  );
}
