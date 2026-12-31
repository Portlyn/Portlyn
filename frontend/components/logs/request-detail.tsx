import { LinkButton } from "@/components/ui/button";
import { Facts } from "@/components/ui/panel";
import { formatBytes } from "@/lib/port-forwards";
import type { AccessLogEntry } from "@/lib/types";
import { formatDuration, formatExact } from "./format";
import { requestResult } from "./request-result";

export function RequestDetail({ entry }: { entry: AccessLogEntry }) {
  return (
    <Facts
      narrow
      items={[
        ["Result", requestResult(entry)],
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
        ["Client", entry.remote_addr],
        entry.peer_addr && entry.peer_addr !== entry.remote_addr ? ["Through proxy", entry.peer_addr] : null,
        entry.user_email ? ["User", entry.user_email] : null,
        ["Time", formatExact(entry.time)],
        ["Duration", formatDuration(entry.latency_ms)],
        ["Size", formatBytes(entry.bytes)],
        entry.user_agent ? ["Browser", entry.user_agent] : null,
        entry.referer ? ["Came from", entry.referer] : null,
        entry.request_id ? ["Request ID", entry.request_id] : null
      ]}
    />
  );
}
