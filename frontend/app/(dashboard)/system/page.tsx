"use client";

import { type Problem, problemsOf } from "@/components/system/problems";
import styles from "@/components/system/system.module.css";
import { SystemFacts } from "@/components/system/system-facts";
import { LoadingRows } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import type { SystemOverview, TunnelSettings, UpdateStatus } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

const columns: Column<Problem>[] = [
  { key: "area", label: "Concerns", width: "110px", show: "tablet", render: (item) => <span className="muted">{item.area}</span> },
  {
    key: "tone",
    label: "Severity",
    width: "100px",
    render: (item) => <Status tone={item.tone}>{item.tone === "bad" ? "Error" : "Warning"}</Status>
  }
];

export default function SystemPage() {
  const { data, error, reload } = useResource(
    () =>
      Promise.all([
        apiFetch<SystemOverview>("/api/v1/system/overview"),
        apiFetch<TunnelSettings>("/api/v1/tunnel/settings"),
        apiFetch<UpdateStatus>("/api/v1/system/update")
      ]),
    "The state of the system could not be loaded.",
    30_000
  );

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {data ? (
        <>
          <Panel>
            <PanelHead title="Problems" />
            <DataTable
              items={problemsOf(data[0])}
              rowKey={(item) => item.key}
              mainLabel="Problem"
              mainWidth="minmax(0, 1fr)"
              main={(item) => ({
                title: <span className={styles.wrap}>{item.title}</span>,
                sub: item.text && <span className={styles.wrap}>{item.text}</span>,
                href: item.href
              })}
              columns={columns}
              empty="No problems found."
            />
          </Panel>
          <SystemFacts overview={data[0]} tunnel={data[1]} update={data[2]} />
        </>
      ) : error ? null : (
        <Panel>
          <LoadingRows rows={6} />
        </Panel>
      )}
    </PageStack>
  );
}
