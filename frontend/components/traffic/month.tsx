import { LinkButton } from "@/components/ui/button";
import { Panel, PanelHead } from "@/components/ui/panel";
import { cx } from "@/lib/cx";
import { formatNumber } from "@/lib/format";
import { formatBytes } from "@/lib/port-forwards";
import { monthUse, type TrafficMonth } from "@/lib/traffic";
import styles from "./traffic.module.css";

const monthName = new Intl.DateTimeFormat("en", { month: "long", timeZone: "UTC" });

const limitText = (month: TrafficMonth) => (month.limit_gb > 0 ? `of ${formatNumber(month.limit_gb)} GB` : "");

function Meter({ month }: { month: TrafficMonth }) {
  const use = monthUse(month);
  if (!use) return null;
  return (
    <div
      className={styles.meter}
      role="meter"
      aria-label="Used this month"
      aria-valuenow={Math.min(use.percent, 100)}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuetext={`${use.percent} percent`}
    >
      <span className={cx(use.tone === "warn" && styles.warn, use.tone === "bad" && styles.bad)} style={{ width: `${use.width}%` }} />
    </div>
  );
}

export function MonthLine({ month }: { month: TrafficMonth }) {
  return (
    <div className={styles.foot}>
      <span>
        {monthName.format(new Date(month.since))}: {formatBytes(month.bytes)} {limitText(month)}
      </span>
      <Meter month={month} />
    </div>
  );
}

export function MonthPanel({ month }: { month: TrafficMonth }) {
  const use = monthUse(month);
  return (
    <Panel>
      <PanelHead title={monthName.format(new Date(month.since))}>
        <LinkButton href="/settings?area=requests">{use ? "Change limit" : "Set a limit"}</LinkButton>
      </PanelHead>
      <div className={styles.month}>
        <strong>
          {formatBytes(month.bytes)}
          {use ? <small>{`${limitText(month)}, ${use.percent}%`}</small> : null}
        </strong>
        <Meter month={month} />
      </div>
    </Panel>
  );
}
