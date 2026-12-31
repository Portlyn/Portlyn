"use client";

import { useState } from "react";

import { Panel, PanelHead } from "@/components/ui/panel";
import { apiFetch } from "@/lib/api";
import { cx } from "@/lib/cx";
import { useResource } from "@/lib/use-resource";
import { LOCALE } from "@/lib/format";
import { answerTime, type UptimeHour, uptimeDays, uptimeShare } from "./uptime";
import styles from "./uptime.module.css";

const dayName = new Intl.DateTimeFormat(LOCALE, { dateStyle: "medium" });

export function UptimePanel({ serviceID }: { serviceID: number }) {
  const { data } = useResource(
    () => apiFetch<{ hours: UptimeHour[] }>(`/api/v1/services/${serviceID}/uptime`),
    "The history could not be loaded.",
    60_000
  );
  const [hovered, setHovered] = useState<number | null>(null);
  if (!data || data.hours.length === 0) return null;

  const days = uptimeDays(data.hours);
  const total = uptimeShare(days);
  const speed = answerTime(data.hours);
  const focus = days.find((day) => day.start === hovered);
  return (
    <Panel>
      <PanelHead title="Uptime" note={speed === null ? undefined : `answers in ${speed} ms`}>
        <span>{total}</span>
      </PanelHead>
      <div className={styles.chart}>
        <div className={styles.days} role="img" aria-label={`${total} in the last 30 days`} onPointerLeave={() => setHovered(null)}>
          {days.map((day) => (
            <span key={day.start} className={cx(day.checks > 0 && styles.known)} onPointerEnter={() => setHovered(day.start)}>
              {day.failures > 0 ? <span style={{ height: `max(6px, ${(day.failures / day.checks) * 100}%)` }} /> : null}
            </span>
          ))}
        </div>
        <div className={styles.axis} aria-hidden>
          <span>30 days</span>
          {focus ? (
            <span>
              {dayName.format(focus.start)}, {uptimeShare([focus]) ?? "not checked"}
            </span>
          ) : null}
          <span>Today</span>
        </div>
      </div>
    </Panel>
  );
}
