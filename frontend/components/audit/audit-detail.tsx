import { PlaceValue } from "@/components/access/place-value";
import { formatDuration, formatExact } from "@/components/logs/format";
import styles from "@/components/logs/logs.module.css";
import { placeOfDetails } from "@/components/logs/request-result";
import { LinkButton } from "@/components/ui/button";
import { Facts } from "@/components/ui/panel";
import type { AuditLog } from "@/lib/types";
import {
  type AuditNames,
  describeActor,
  describeResult,
  describeSubject,
  parseDetails,
  resourceLink,
  resources
} from "./audit-events";

export function AuditDetail({ item, names }: { item: AuditLog; names: AuditNames }) {
  const details = parseDetails(item.details);
  const kind = resources[item.resource_type]?.label ?? item.resource_type;
  const name = item.action === "proxy_access" ? names[item.resource_type]?.get(item.resource_id ?? 0) : describeSubject(item, names);
  const subject = name || kind;
  const link = resourceLink(item, names);
  const result = describeResult(item);
  const place = details && typeof details === "object" ? placeOfDetails(details) : {};
  return (
    <>
      <Facts
        narrow
        items={[
          result ? ["Result", result] : null,
          name || link
            ? [
                "Concerns",
                link ? (
                  <LinkButton key="link" variant="link" href={link}>
                    {subject}
                  </LinkButton>
                ) : (
                  subject
                )
              ]
            : null,
          ["User", describeActor(item, names)],
          ["Time", formatExact(item.timestamp)],
          item.path ? ["Request", `${item.method ?? ""} ${item.host ?? ""}${item.path}`.trim()] : null,
          item.remote_addr ? ["Client", item.remote_addr] : null,
          place.country || place.asn ? ["Comes from", <PlaceValue key="place" place={place} />] : null,
          item.latency_ms ? ["Duration", formatDuration(item.latency_ms)] : null,
          item.user_agent ? ["Browser", item.user_agent] : null,
          item.request_id ? ["Request ID", item.request_id] : null,
          ["Entry", String(item.id)]
        ]}
      />
      {details ? <pre className={styles.raw}>{typeof details === "string" ? details : JSON.stringify(details, null, 2)}</pre> : null}
    </>
  );
}
