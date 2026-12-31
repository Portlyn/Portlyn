import { connect, createServer } from "node:net";
import type { AddressInfo } from "node:net";

/** A Minecraft server that only tells who is playing. */
export async function startGameServer(motd: string) {
  const status = Buffer.from(
    JSON.stringify({ version: { name: "26.1", protocol: 800 }, players: { max: 8, online: 3 }, description: { text: motd } })
  );
  const body = Buffer.concat([Buffer.from([0]), length(status.length), status]);
  const answer = Buffer.concat([length(body.length), body]);
  const server = createServer((socket) => {
    socket.on("error", () => socket.destroy());
    socket.once("data", () => socket.write(answer));
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  return {
    port: (server.address() as AddressInfo).port,
    close: () => new Promise((resolve) => server.close(resolve))
  };
}

function length(value: number) {
  const bytes: number[] = [];
  do {
    bytes.push((value & 0x7f) | (value > 0x7f ? 0x80 : 0));
    value >>>= 7;
  } while (value > 0);
  return Buffer.from(bytes);
}

/** What a game sees that asks the server at this port, empty when it is turned away. */
export function askGame(host: string, port: number) {
  return new Promise<string>((resolve) => {
    let answer = "";
    const socket = connect(port, host, () => socket.write(Buffer.from([1, 0])));
    socket.setTimeout(2_000, () => socket.destroy());
    socket.on("data", (chunk) => {
      answer += chunk.toString("utf8");
      socket.end();
    });
    socket.on("error", () => socket.destroy());
    socket.on("close", () => resolve(answer));
  });
}
