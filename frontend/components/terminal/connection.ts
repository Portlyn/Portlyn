import { t } from "@/lib/language";

export interface TerminalInfo {
  id: number;
  name: string;
  kind: "ssh" | "vnc";
}

export async function readTerminalInfo(): Promise<TerminalInfo> {
  const response = await fetch("/_portlyn/terminal/info", { headers: { Accept: "application/json" }, cache: "no-store" });
  if (!response.ok) throw new Error(String(response.status));
  return response.json();
}

export function openSocket() {
  const { protocol, host } = window.location;
  const socket = new WebSocket(`${protocol === "https:" ? "wss" : "ws"}://${host}/_portlyn/terminal/connect`);
  socket.binaryType = "arraybuffer";
  return socket;
}

const REASON_CODE = 4000;

/** Browsers do not tell why a connection was refused, the plain request does. */
export async function endReason(event: Pick<CloseEvent, "code" | "reason">) {
  if (event.code === REASON_CODE) return event.reason;
  try {
    await readTerminalInfo();
  } catch (error) {
    if (error instanceof Error && /^40[13]$/.test(error.message)) return "access_removed";
  }
  return "connection_lost";
}

export interface Ending {
  text: string;
  /** Signing in to the hub again is the only way on. */
  signIn?: boolean;
  /** The credentials may be used again without typing them. */
  resume?: boolean;
  /** Nothing went wrong. */
  calm?: boolean;
}

export function endingOf(reason: string, name: string): Ending {
  const texts: Record<string, Ending> = {
    exited: { text: t("terminal.ended"), calm: true },
    closed: { text: t("terminal.disconnected"), calm: true },
    ended_by_admin: { text: t("terminal.endedByAdmin") },
    access_removed: { text: t("terminal.accessRemoved"), signIn: true },
    lockdown: { text: t("terminal.lockdown") },
    idle: { text: t("terminal.idle") },
    hub_stopped: { text: t("terminal.restarted"), resume: true },
    connection_lost: { text: t("terminal.connectionLost"), resume: true },
    too_many_sessions: { text: t("terminal.tooMany") },
    target_unreachable: { text: t("terminal.unreachable", { name }) },
    target_refused: { text: t("terminal.nothingThere", { name }) },
    target_blocked: { text: t("terminal.blocked") },
    target_waking: { text: t("terminal.waking", { name }), resume: true },
    node_offline: { text: t("terminal.nodeOffline", { name }) },
    wrong_protocol: { text: t("terminal.noSSH", { name }) },
    login_failed: { text: t("terminal.loginFailed") },
    login_timeout: { text: t("terminal.loginTimeout") },
    key_unreadable: { text: t("terminal.keyUnreadable") },
    passphrase_wrong: { text: t("error.wrong_passphrase") },
    shell_refused: { text: t("terminal.shellRefused", { name }) },
    host_key_unknown: { text: t("terminal.hostKeyUnknown") },
    host_key_changed: { text: t("terminal.hostKeyChanged", { name }) },
    host_key_declined: { text: t("connection.none"), calm: true }
  };
  return texts[reason] ?? { text: t("terminal.failed") };
}
