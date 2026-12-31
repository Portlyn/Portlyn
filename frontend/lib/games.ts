import type { GameStatus, PortProtocol } from "@/lib/types";

export interface GamePorts {
  protocol: PortProtocol;
  first: number;
  count: number;
}

export interface Game {
  id: string;
  name: string;
  ports: GamePorts[];
  port_optional: boolean;
}

/** Ports a game needs beside the one players type. */
export function sidePorts(game: Game) {
  return game.ports.slice(1);
}

export function playersText(status: GameStatus) {
  if (!status.online) {
    return "Not answering";
  }
  return status.max_players > 0 ? `${status.players} of ${status.max_players}` : "Online";
}
