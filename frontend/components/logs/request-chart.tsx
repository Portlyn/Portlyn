"use client";

import { useState } from "react";

import { formatDateTime } from "@/lib/format";
import type { AccessLogEntry } from "@/lib/types";
import styles from "./logs.module.css";
import { type Bucket, requestHistory, stepLabel } from "./request-buckets";

const BAR = 26;
const clock = new Intl.DateTimeFormat("de-DE", { timeStyle: "short" });
const exactClock = new Intl.DateTimeFormat("de-DE", { timeStyle: "medium" });

export function RequestChart({ entries, complete, wide }: { entries: AccessLogEntry[]; complete: boolean; wide?: boolean }) {
  const [hovered, setHovered] = useState<number | null>(null);
  const history = requestHistory(entries, complete);
  if (!history) return null;

  const { buckets, seconds, peak } = history;
  const first = buckets[0];
  const last = buckets[buckets.length - 1];
  const oneDay = new Date(first.start).toDateString() === new Date(last.start).toDateString();
  const label = (bucket: Bucket) => (oneDay ? (seconds < 60 ? exactClock : clock).format(bucket.start) : formatDateTime(new Date(bucket.start).toISOString()));
  const share = (value: number) => (value === 0 ? 0 : `max(2px, ${(value / peak) * 96}%)`);
  const focus = buckets.find((bucket) => bucket.start === hovered);
  const failed = buckets.reduce((sum, bucket) => sum + bucket.failed, 0);

  return (
    <div className={styles.chart} style={wide ? undefined : { maxWidth: buckets.length * BAR + 32 }}>
      <div
        className={styles.bars}
        role="img"
        aria-label={`Requests per ${stepLabel(seconds)}, at most ${peak}. ${failed} of ${entries.length} failed.`}
        onPointerLeave={() => setHovered(null)}
      >
        {buckets.map((bucket) => (
          <div key={bucket.start} className={styles.bar} onPointerEnter={() => setHovered(bucket.start)}>
            {bucket.failed ? <span className={styles.failed} style={{ height: share(bucket.failed) }} /> : null}
            {bucket.total > bucket.failed ? <span style={{ height: share(bucket.total - bucket.failed) }} /> : null}
          </div>
        ))}
      </div>
      <div className={styles.axis} aria-hidden>
        <span>{label(first)}</span>
        {focus ? (
          <span>
            {label(focus)}, {focus.total} {focus.total === 1 ? "request" : "requests"}
            {focus.failed ? `, ${focus.failed} failed` : ""}
          </span>
        ) : (
          <span>
            Up to {peak} per {stepLabel(seconds)}
            <span className={styles.legend}>failed</span>
          </span>
        )}
        <span>{label(last)}</span>
      </div>
    </div>
  );
}
