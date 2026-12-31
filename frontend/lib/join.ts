import { formatDateTime } from "@/lib/format";
import { t } from "@/lib/language";
import type { GameStatus, PortForward } from "@/lib/types";

export interface JoinGuest {
  id: number;
  name: string;
  addresses: string[];
  allowed: boolean;
  joined_at: string;
  seen_at: string;
}

export interface JoinLink {
  id: number;
  name: string;
  url?: string;
  /** Made by people who joined from their start page. It has no address to pass on. */
  start_page?: boolean;
  active: boolean;
  expires_at: string | null;
  port_forward_ids: number[];
  guests: JoinGuest[];
  created_at: string;
}

export interface JoinView {
  name: string;
  expires_at: string | null;
  joined: boolean;
  key?: string;
  guest_name?: string;
  ports?: Array<{ name: string; game: string; address: string; paused: boolean; refused: boolean; status?: GameStatus }>;
  ipv4: boolean;
  ipv6: boolean;
  missing_ipv4: boolean;
  probe?: { url: string; ticket: string };
}

/** What to tell somebody whose addresses are not all known. */
export function addressNote(view: Pick<JoinView, "ipv4" | "ipv6" | "missing_ipv4">) {
  if (!view.ipv4 && !view.ipv6) {
    return t("join.unseen");
  }
  return view.missing_ipv4 ? t("join.onlyIPv6") : null;
}

export type JoinEnd = "tonight" | "week" | "always";

export const joinEnds: Array<{ value: JoinEnd; label: string }> = [
  { value: "tonight", label: "Tonight" },
  { value: "week", label: "One week" },
  { value: "always", label: "Always" }
];

const HOUR = 3_600_000;

/** Tonight ends at six in the morning, and never within the next three hours. */
export function endOf(choice: JoinEnd, now = new Date()) {
  if (choice === "always") {
    return null;
  }
  const end = new Date(now);
  if (choice === "week") {
    end.setDate(end.getDate() + 7);
    return end.toISOString();
  }
  end.setHours(6, 0, 0, 0);
  while (end.getTime() - now.getTime() < 3 * HOUR) {
    end.setDate(end.getDate() + 1);
  }
  return end.toISOString();
}

export function endText(link: Pick<JoinLink, "active" | "expires_at">) {
  if (!link.active) {
    return "Ended";
  }
  return link.expires_at ? `Until ${formatDateTime(link.expires_at)}` : "No end";
}

/** How many people may use a port because of a link. */
export function guestsOf(port: Pick<PortForward, "id">, links: JoinLink[]) {
  return links
    .filter((link) => link.active && link.port_forward_ids.includes(port.id))
    .reduce((sum, link) => sum + link.guests.filter((guest) => guest.allowed).length, 0);
}

/** The port and the others that belong to the same game server. */
export function portsOfServer(port: PortForward, all: PortForward[]) {
  return all
    .filter(
      (item) =>
        item.id === port.id ||
        (port.game !== "" && item.game === port.game && item.target_host === port.target_host && item.node_id === port.node_id && !item.hostname && !port.hostname)
    )
    .map((item) => item.id);
}

const STORE = "portlyn-join-";

/** The key of this browser for a link. Private windows may refuse storage, then every visit is a new guest. */
export function readGuestKey(token: string) {
  try {
    return window.localStorage.getItem(STORE + token.slice(0, 12)) ?? undefined;
  } catch {
    return undefined;
  }
}

export function keepGuestKey(token: string, key: string) {
  try {
    window.localStorage.setItem(STORE + token.slice(0, 12), key);
  } catch {
    return;
  }
}

/**
 * Shows the ticket from the other IP version of this machine. Pages cannot pick
 * the version of a request, but WebRTC talks to a literal address. The game port
 * itself answers in place of a TURN server and refuses in the end.
 */
export async function showTicket(probe: { url: string; ticket: string }, timeout = 6000) {
  if (typeof RTCPeerConnection === "undefined") {
    return;
  }
  const peer = new RTCPeerConnection({
    iceServers: [{ urls: probe.url, username: probe.ticket, credential: "join" }],
    iceTransportPolicy: "relay"
  });
  try {
    const done = new Promise<void>((resolve) => {
      window.setTimeout(resolve, timeout);
      peer.onicegatheringstatechange = () => {
        if (peer.iceGatheringState === "complete") resolve();
      };
    });
    peer.createDataChannel("join");
    await peer.setLocalDescription();
    await done;
  } finally {
    peer.close();
  }
}
