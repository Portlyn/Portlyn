import { placeText } from "@/lib/limits";
import type { AccessLogEntry } from "@/lib/types";
import { formatClock, formatDuration, statusTone } from "./format";
import type { LogColumn } from "./log-list";
import styles from "./logs.module.css";
import { RequestDetail } from "./request-detail";

const requestColumns: LogColumn<AccessLogEntry>[] = [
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
  {
    key: "place",
    width: "26ch",
    wide: true,
    quiet: true,
    render: (entry) => (
      <span title={placeText(entry)}>
        {entry.country} {entry.operator}
      </span>
    )
  },
  { key: "client", width: "15ch", roomy: true, quiet: true, render: (entry) => entry.device || entry.remote_addr },
  { key: "duration", width: "7ch", align: "end", quiet: true, render: (entry) => formatDuration(entry.latency_ms) }
];

export function columnsFor(entries: AccessLogEntry[]) {
  const places = entries.some((entry) => entry.country || entry.asn);
  return places ? requestColumns : requestColumns.filter((column) => column.key !== "place");
}

export function requestDetail(entry: AccessLogEntry) {
  return { title: `${entry.status} at ${formatClock(entry.time)}`, body: <RequestDetail entry={entry} /> };
}
