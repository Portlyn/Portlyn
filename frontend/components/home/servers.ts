import { apiFetch } from "@/lib/api";
import { addressNote, type JoinView, showTicket } from "@/lib/join";
import { t } from "@/lib/language";
import type { GameStatus } from "@/lib/types";

export interface MyServer {
  id: number;
  name: string;
  game: string;
  address: string;
  status?: GameStatus;
  /** The address of this visitor has to join first. */
  join: boolean;
  refused: boolean;
}

export function stateOf(server: MyServer): { label: string; tone?: "wrong" | "quiet" } | null {
  if (server.refused) return { label: t("join.refused"), tone: "wrong" };
  if (!server.status) return null;
  const { online, players, max_players } = server.status;
  if (!online) return { label: t("home.down"), tone: "wrong" };
  if (players > 0) return { label: players === 1 ? t("home.onePlaying") : t("home.playing", { players }) };
  return { label: max_players > 0 ? t("home.nobodyPlaying") : t("home.online"), tone: "quiet" };
}

export function matchingServers(servers: MyServer[], query: string) {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return servers.filter((server) => words.every((word) => `${server.name} ${server.game} ${server.address}`.toLowerCase().includes(word)));
}

/** Lets this address in, then looks for the one with the other IP version. Resolves to what is still missing. */
export async function joinServer(server: MyServer, joined: () => Promise<unknown>) {
  const send = () => apiFetch<JoinView>(`/api/v1/me/ports/${server.id}/join`, { method: "POST" });
  let view = await send();
  await joined();
  if (view.probe) {
    await showTicket(view.probe).catch(() => undefined);
    view = await send();
  }
  return addressNote(view);
}
