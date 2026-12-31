import { CopyButton } from "@/components/ui/notice";
import { Status, type Tone } from "@/components/ui/status";
import type { Column } from "@/components/ui/table";
import { playersText } from "@/lib/games";
import { guestsOf, type JoinLink } from "@/lib/join";
import { formatBytes, formatPortRange } from "@/lib/port-forwards";
import type { PortForward, PortForwardStatus } from "@/lib/types";
import styles from "./ports.module.css";

const states: Record<PortForwardStatus["state"], { tone: Tone; label: string }> = {
  listening: { tone: "ok", label: "Open" },
  pending: { tone: "wait", label: "Waiting for node" },
  error: { tone: "bad", label: "Error" },
  disabled: { tone: "off", label: "Paused" },
  lockdown: { tone: "warn", label: "Lockdown" }
};

export function portState(item: PortForward, links: JoinLink[]): { tone: Tone; label: string; title?: string } {
  const { state, error, unpublished } = item.status;
  if (error || state !== "listening") {
    const label = error?.includes("already in use") ? "Port is taken" : error || states[state].label;
    return { tone: states[state].tone, label, ...(error ? { title: error } : {}) };
  }
  if (unpublished?.length) {
    return { tone: "bad", label: "Not published in Docker" };
  }
  if (!item.join_required) {
    return states.listening;
  }
  const guests = guestsOf(item, links);
  if (guests === 0) {
    return item.ip_allowlist.length > 0 ? { tone: "ok", label: "Allowed networks" } : { tone: "wait", label: "Nobody joined yet" };
  }
  return { tone: "ok", label: guests === 1 ? "1 friend" : `${guests} friends` };
}

export function portColumns(links: JoinLink[]): Column<PortForward>[] {
  return [
    {
      key: "address",
      label: "Address",
      width: "minmax(0, 1.5fr)",
      show: "tablet",
      render: (item) =>
        item.address ? (
          <span className={styles.address}>
            <span>{item.address}</span>
            <CopyButton value={item.address} label={`Copy ${item.address}`} />
          </span>
        ) : null
    },
    {
      key: "players",
      label: "Players",
      width: "120px",
      show: "tablet",
      render: (item) => (item.game_status ? <span title={item.game_status.version}>{playersText(item.game_status)}</span> : null)
    },
    {
      key: "target",
      label: "Target",
      width: "minmax(0, 1.4fr)",
      show: "desktop",
      render: (item) => (
        <>
          {item.node_id ? item.node_name || `Node ${item.node_id}` : "This server"}
          <span className="muted">
            , {item.target_host}:{formatPortRange(item.target_port, item.port_count)}
          </span>
        </>
      )
    },
    {
      key: "traffic",
      label: "Connections",
      width: "130px",
      show: "desktop",
      render: (item) => (
        <>
          {item.status.active} open<span className="muted">, {formatBytes(item.status.rx_bytes + item.status.tx_bytes)}</span>
        </>
      )
    },
    {
      key: "status",
      label: "Status",
      width: "minmax(150px, 1.2fr)",
      render: (item) => {
        const { tone, label, title } = portState(item, links);
        return (
          <Status tone={tone} title={title ?? label}>
            {label}
            {item.status.denied > 0 ? `, ${item.status.denied} refused` : ""}
          </Status>
        );
      }
    }
  ];
}
