"use client";

import { IconExternalLink, IconRefresh } from "@tabler/icons-react";
import { useState } from "react";

import styles from "@/components/exposure/exposure.module.css";
import { ExposureDrawer } from "@/components/exposure/exposure-drawer";
import { findingsOf, resultOf } from "@/components/exposure/findings";
import { AppIcon } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { toast } from "@/components/ui/toast";
import { apiFetch } from "@/lib/api";
import { formatRelative } from "@/lib/format";
import { isWildcardHost, serviceHostname } from "@/lib/service-host";
import type { ExposureReport, Service } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

const AT_ONCE = 3;

interface Row {
  service: Service;
  report?: ExposureReport;
}

function scan(service: Service) {
  return apiFetch<ExposureReport>(`/api/v1/services/${service.id}/exposure-scan`, { method: "POST" });
}

export default function ExposurePage() {
  const { data, error, reload, setData } = useResource(
    () => Promise.all([apiFetch<Service[]>("/api/v1/services"), apiFetch<ExposureReport[]>("/api/v1/exposure-reports")]),
    "The results could not be loaded."
  );
  const [open, setOpen] = useState<number | null>(null);
  const [checking, setChecking] = useState<ReadonlySet<number>>(new Set());
  const [progress, setProgress] = useState<{ done: number; total: number } | null>(null);

  const rows = (data?.[0] ?? [])
    .map((service): Row => ({ service, report: data?.[1].find((report) => report.service_id === service.id) }))
    .sort((a, b) => (a.report?.score ?? 101) - (b.report?.score ?? 101));
  const checkable = rows.map((row) => row.service).filter((service) => !isWildcardHost(serviceHostname(service)));
  const current = rows.find((row) => row.service.id === open);

  const check = async (service: Service) => {
    setChecking((now) => new Set(now).add(service.id));
    try {
      const report = await scan(service);
      setData((now) => now && [now[0], [...now[1].filter((item) => item.service_id !== service.id), report]]);
    } finally {
      setChecking((now) => new Set([...now].filter((id) => id !== service.id)));
    }
  };

  const checkOne = (service: Service) => check(service).catch((err) => toast.error(err, `${service.name} could not be checked.`));

  const checkAll = async () => {
    const queue = [...checkable];
    const failed: string[] = [];
    setProgress({ done: 0, total: queue.length });
    const worker = async () => {
      for (let service = queue.shift(); service; service = queue.shift()) {
        const { name } = service;
        await check(service).catch(() => failed.push(name));
        setProgress((now) => now && { ...now, done: now.done + 1 });
      }
    };
    await Promise.all(Array.from({ length: AT_ONCE }, worker));
    setProgress(null);
    if (failed.length > 0) {
      toast.error(null, `Could not be checked: ${failed.join(", ")}`);
    } else {
      toast.success("All services checked.");
    }
  };

  const columns: Column<Row>[] = [
    {
      key: "result",
      label: "Result",
      width: "190px",
      render: ({ service, report }) => {
        if (checking.has(service.id)) return <Status tone="wait">Checking</Status>;
        if (isWildcardHost(serviceHostname(service))) return <span className="muted">Not possible</span>;
        if (!report) return <span className="muted">Not checked</span>;
        const result = resultOf(findingsOf(report));
        return (
          <>
            <Status tone={result.tone}>{result.label}</Status>
            <span className={`muted ${styles.score}`}>, {report.score} of 100</span>
          </>
        );
      }
    },
    {
      key: "findings",
      label: "Findings",
      width: "minmax(0, 1.6fr)",
      show: "tablet",
      render: ({ report }) => {
        const labels = report ? findingsOf(report).map((finding) => finding.label) : [];
        return (
          <span title={labels.join(", ")}>
            {labels.slice(0, 2).join(", ")}
            {labels.length > 2 ? <span className="muted"> and {labels.length - 2} more</span> : null}
          </span>
        );
      }
    },
    {
      key: "checked",
      label: "Last check",
      width: "120px",
      show: "desktop",
      render: ({ report }) => <span className="muted">{formatRelative(report?.checked_at)}</span>
    }
  ];

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Exposure">
          <Button variant="primary" disabled={progress !== null || checkable.length === 0} onClick={() => void checkAll()}>
            {progress ? `Checked ${progress.done} of ${progress.total}` : "Check all"}
          </Button>
        </PanelHead>
        {data ? (
          <DataTable
            items={rows}
            rowKey={(row) => row.service.id}
            mainLabel="Service"
            mainWidth="minmax(0, 1.2fr)"
            main={({ service }) => ({
              title: service.name,
              sub: `${serviceHostname(service)}${service.path === "/" ? "" : service.path}`,
              icon: <AppIcon hints={[service.name, service.target_url]} />,
              onClick: () => setOpen(service.id)
            })}
            columns={columns}
            actions={({ service }) => (
              <RowMenu
                label={`Actions for ${service.name}`}
                entries={[
                  {
                    label: "Check now",
                    icon: <IconRefresh />,
                    disabled: checking.has(service.id) || !checkable.includes(service),
                    onSelect: () => void checkOne(service)
                  },
                  { label: "Open service", icon: <IconExternalLink />, href: `/services/detail?id=${service.id}` }
                ]}
              />
            )}
            empty="Shows how your services look from the outside once there are some."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>
      <ExposureDrawer
        service={current?.service ?? null}
        report={current?.report}
        checking={current ? checking.has(current.service.id) : false}
        onCheck={(service) => void checkOne(service)}
        onClose={() => setOpen(null)}
      />
    </PageStack>
  );
}
