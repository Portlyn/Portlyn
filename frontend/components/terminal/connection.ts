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
    exited: { text: "Session ended", calm: true },
    closed: { text: "Disconnected", calm: true },
    ended_by_admin: { text: "An admin ended this session." },
    access_removed: { text: "You no longer have access.", signIn: true },
    idle: { text: "Ended after 30 minutes without input." },
    hub_stopped: { text: "Portlyn was restarted.", resume: true },
    connection_lost: { text: "Connection lost.", resume: true },
    too_many_sessions: { text: "Too many open sessions. Close another one first." },
    target_unreachable: { text: `${name} does not answer.` },
    target_refused: { text: `Nothing runs at the address of ${name}.` },
    target_blocked: { text: "Portlyn is not allowed to connect to this address." },
    target_waking: { text: `${name} is waking up. Try again in a moment.`, resume: true },
    node_offline: { text: `The node of ${name} is offline.` },
    wrong_protocol: { text: `No SSH server answers at the address of ${name}.` },
    login_failed: { text: "Wrong user name, password or key." },
    login_timeout: { text: "Signing in took too long." },
    key_unreadable: { text: "This is not a private key in OpenSSH or PEM format." },
    passphrase_wrong: { text: "Wrong passphrase." },
    shell_refused: { text: `${name} does not open a shell for this user.` },
    host_key_unknown: { text: "An admin has to connect first and confirm this machine." },
    host_key_changed: {
      text: `${name} identifies itself with another key than before. An admin has to check the machine and forget the old key on the page of this service.`
    },
    host_key_declined: { text: "Not connected", calm: true }
  };
  return texts[reason] ?? { text: "The connection failed." };
}
