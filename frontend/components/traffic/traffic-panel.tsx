"use client";

import Link from "next/link";
import { type ReactNode, useEffect, useState } from "react";

import { useQuery } from "@/components/logs/use-query";
import { EmptyRow, LoadingRows } from "@/components/ui/empty";
import { Segments } from "@/components/ui/field";
import { LoadError } from "@/components/ui/notice";
import { Panel, PanelFoot, PanelHead } from "@/components/ui/panel";
import { formatNumber } from "@/lib/format";
import { formatBytes } from "@/lib/port-forwards";
import { type Period, periodQuery, periods, type Traffic, trafficTotals } from "@/lib/traffic";
import { MonthLine } from "./month";
import styles from "./traffic.module.css";
import { TrafficChart } from "./traffic-chart";

const REFRESH_MS = 60_000;

export function useTraffic(period: Period, serviceID?: number) {
  const service = serviceID ? `&service_id=${serviceID}` : "";
  const answer = useQuery<Traffic>(`/api/v1/traffic?${periodQuery(period)}${service}`, "The traffic could not be loaded.");
  const { reload } = answer;
  useEffect(() => {
    const timer = window.setInterval(() => {
      if (!document.hidden) reload();
    }, REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [reload]);
  return answer;
}

function Tile({ label, value, href }: { label: string; value: string; href?: string }) {
  const content = (
    <>
      <span>{label}</span>
      <strong>{value}</strong>
    </>
  );
  return href ? (
    <Link href={href} className={styles.tile}>
      {content}
    </Link>
  ) : (
    <div className={styles.tile}>{content}</div>
  );
}

export function TrafficView({
  traffic,
  error,
  reload,
  period,
  onPeriod,
  serviceID,
  action
}: {
  traffic: Traffic | null;
  error: string | null;
  reload: () => void;
  period: Period;
  onPeriod: (period: Period) => void;
  serviceID?: number;
  action?: ReactNode;
}) {
  const sums = trafficTotals(traffic?.hours ?? []);
  const log = `/access-log?${serviceID ? `service=${serviceID}&` : ""}`;
  return (
    <Panel>
      <PanelHead title="Traffic">
        <Segments label="Period" value={period} options={periods} onChange={onPeriod} />
        {action}
      </PanelHead>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {!traffic ? (
        error ? null : (
          <LoadingRows rows={3} />
        )
      ) : traffic.hours.length === 0 ? (
        <EmptyRow>No requests in this time.</EmptyRow>
      ) : (
        <>
          <div className={styles.tiles}>
            <Tile label="Requests" value={formatNumber(sums.requests)} />
            <Tile label={period === "1" ? "Visitors today" : "Visitors per day"} value={formatNumber(traffic.daily_visitors)} />
            <Tile label="Refused" value={formatNumber(sums.refused)} href={sums.refused > 0 ? `${log}outcome=refused` : undefined} />
            <Tile label="Failed" value={formatNumber(sums.errors)} href={sums.errors > 0 ? `${log}q=5xx` : undefined} />
            <Tile label="Volume" value={formatBytes(sums.bytes)} />
          </div>
          <TrafficChart hours={traffic.hours} period={period} />
        </>
      )}
      {action && traffic?.month && traffic.month.limit_gb > 0 ? (
        <PanelFoot>
          <MonthLine month={traffic.month} />
        </PanelFoot>
      ) : null}
    </Panel>
  );
}

export function TrafficPanel({ serviceID, action }: { serviceID?: number; action?: ReactNode }) {
  const [period, setPeriod] = useState<Period>("1");
  const { data, error, reload } = useTraffic(period, serviceID);
  return <TrafficView traffic={data} error={error} reload={reload} period={period} onPeriod={setPeriod} serviceID={serviceID} action={action} />;
}
