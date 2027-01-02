import { PlaceValue } from "@/components/access/place-value";
import { LinkButton } from "@/components/ui/button";
import { Facts } from "@/components/ui/panel";
import { formatBytes } from "@/lib/port-forwards";
import type { AccessLogEntry } from "@/lib/types";
import { formatDuration, formatExact } from "./format";
import styles from "./logs.module.css";
import { RefusalFix } from "./refusal-fix";
import { requestResult, ways } from "./request-result";

export function RequestDetail({ entry }: { entry: AccessLogEntry }) {
  return (
    <Facts
      narrow
      items={[
        [
          "Result",
          <span key="result" className={styles.result}>
            {requestResult(entry)}
            <RefusalFix entry={entry} />
          </span>
        ],
        entry.access_rule ? ["Access rule", entry.access_rule] : null,
        entry.service_id
          ? [
              "Service",
              <LinkButton key="service" variant="link" href={`/services/detail?id=${entry.service_id}`}>
                {entry.service_name || `Service ${entry.service_id}`}
              </LinkButton>
            ]
          : null,
        ["Request", `${entry.method} ${entry.host}${entry.path}`],
        entry.remote_addr ? ["Client", entry.remote_addr] : null,
        entry.country || entry.asn ? ["Comes from", <PlaceValue key="place" place={entry} />] : null,
        entry.peer_addr && entry.peer_addr !== entry.remote_addr ? ["Through proxy", entry.peer_addr] : null,
        entry.way ? ["Let in by", ways[entry.way] ?? entry.way] : null,
        entry.user_email ? ["User", entry.user_email] : null,
        entry.key_name ? ["Key", entry.key_name] : null,
        entry.client_cert ? ["Device certificate", entry.client_cert] : null,
        entry.device ? ["Device", entry.device] : null,
        ["Time", formatExact(entry.time)],
        ["Duration", formatDuration(entry.latency_ms)],
        ["Size", `${formatBytes(entry.bytes)}${entry.bytes_in ? `, ${formatBytes(entry.bytes_in)} received` : ""}`],
        entry.user_agent ? ["Browser", entry.user_agent] : null,
        entry.referer ? ["Came from", entry.referer] : null,
        entry.request_id ? ["Request ID", entry.request_id] : null
      ]}
    />
  );
}
