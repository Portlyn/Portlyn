"use client";

import { useState } from "react";

import { cx } from "@/lib/cx";
import { formatNumber, LOCALE } from "@/lib/format";
import { type Period, type TrafficBar, type TrafficHour, trafficBars } from "@/lib/traffic";
import styles from "./traffic.module.css";

const clock = new Intl.DateTimeFormat(LOCALE, { timeStyle: "short" });
const day = new Intl.DateTimeFormat(LOCALE, { day: "numeric", month: "short" });

function barLabel({ start }: TrafficBar, period: Period) {
  if (period === "1") return clock.format(start);
  return period === "7" ? `${day.format(start)}, ${clock.format(start)}` : day.format(start);
}

const total = (bar: TrafficBar) => bar.delivered + bar.refused + bar.errors;
const steps: Record<Period, string> = { "1": "hour", "7": "6 hours", "30": "day" };

export function TrafficChart({ hours, period }: { hours: TrafficHour[]; period: Period }) {
  const [hovered, setHovered] = useState<number | null>(null);
  const bars = trafficBars(hours, period);
  const peak = Math.max(1, ...bars.map(total));
  const focus = bars.find((bar) => bar.start === hovered);
  const share = (value: number) => ({ height: `max(2px, ${(value / peak) * 94}%)` });
  const shows = (part: "refused" | "errors") => bars.some((bar) => bar[part] > 0);

  return (
    <div className={styles.chart}>
      <div
        className={styles.bars}
        role="img"
        aria-label={`Requests per ${steps[period]}, at most ${formatNumber(peak)}`}
        onPointerLeave={() => setHovered(null)}
      >
        {bars.map((bar) => (
          <div key={bar.start} className={styles.bar} onPointerEnter={() => setHovered(bar.start)} onPointerDown={() => setHovered(bar.start)}>
            {bar.errors > 0 ? <span className={styles.errors} style={share(bar.errors)} /> : null}
            {bar.refused > 0 ? <span className={styles.refused} style={share(bar.refused)} /> : null}
            {bar.delivered > 0 ? <span style={share(bar.delivered)} /> : null}
          </div>
        ))}
      </div>
      <div className={styles.axis} aria-hidden>
        <span>{barLabel(bars[0], period)}</span>
        {focus ? (
          <span>
            {barLabel(focus, period)}: {formatNumber(total(focus))} {total(focus) === 1 ? "request" : "requests"}
            {focus.refused > 0 ? `, ${formatNumber(focus.refused)} refused` : ""}
            {focus.errors > 0 ? `, ${formatNumber(focus.errors)} failed` : ""}
          </span>
        ) : (
          <span>
            Up to {formatNumber(peak)} per {steps[period]}
            {shows("refused") || shows("errors") ? <span className={styles.legend}>delivered</span> : null}
            {shows("refused") ? <span className={cx(styles.legend, styles.refused)}>refused</span> : null}
            {shows("errors") ? <span className={cx(styles.legend, styles.errors)}>failed</span> : null}
          </span>
        )}
        <span>{period === "1" ? "Now" : "Today"}</span>
      </div>
    </div>
  );
}
