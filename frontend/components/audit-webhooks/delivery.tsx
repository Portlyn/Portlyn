import styles from "@/components/audit-webhooks/audit-webhooks.module.css";
import { Notice } from "@/components/ui/notice";
import { Facts } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { formatDateTime, formatRelative, hasDate } from "@/lib/format";
import type { AuditWebhook } from "@/lib/types";

function failure(item: AuditWebhook) {
  if (!item.last_error) return null;
  return item.last_status > 0 ? `HTTP ${item.last_status}` : item.last_error;
}

export function DeliveryCell({ item }: { item: AuditWebhook }) {
  if (!item.active) return <Status tone="off">Paused</Status>;
  if (!hasDate(item.last_fired_at)) return <span className="muted">Nothing sent yet</span>;
  const when = formatRelative(item.last_fired_at);
  const error = failure(item);
  if (!error) return <span className="muted">{when}</span>;
  return (
    <Status tone="bad" title={item.last_error}>
      <span>
        {error}
        <span className={styles.when}>, {when}</span>
      </span>
    </Status>
  );
}

/** Below the form of an existing webhook. */
export function DeliveryFacts({ item }: { item: AuditWebhook }) {
  const error = failure(item);
  return (
    <div className={styles.facts}>
      <Facts
        items={[
          ["Last delivery", formatDateTime(item.last_fired_at)],
          !error && item.last_status > 0 && ["Answer", `HTTP ${item.last_status}`],
          Boolean(item.secret_preview) && ["Secret", `Starts with ${item.secret_preview}`]
        ]}
      />
      {error ? <Notice>{error === item.last_error ? error : `The last delivery was answered with ${error}.`}</Notice> : null}
    </div>
  );
}
