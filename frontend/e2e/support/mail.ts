import { createServer, type Socket } from "node:net";
import type { AddressInfo } from "node:net";

export type Mail = { to: string[]; subject: string; text: string };

const words = (value: string) =>
  value
    .replace(/\?=\s+=\?/g, "?==?")
    .replace(/=\?utf-8\?([bq])\?([^?]*)\?=/gi, (_, kind: string, body: string) =>
      kind.toLowerCase() === "b" ? Buffer.from(body, "base64").toString("utf8") : quoted(body.replace(/_/g, " "))
    );

function quoted(value: string) {
  const bytes = value.replace(/=\r?\n/g, "").replace(/=([0-9A-F]{2})/gi, (_, hex: string) => String.fromCharCode(parseInt(hex, 16)));
  return Buffer.from(bytes, "latin1").toString("utf8");
}

/** The first text part, links in it are what the tests look for. */
function bodyOf(raw: string): string {
  const split = raw.indexOf("\r\n\r\n");
  const head = raw.slice(0, split).replace(/\r\n[ \t]+/g, " ");
  const body = raw.slice(split + 4);
  const boundary = /boundary="?([^";\r\n]+)/i.exec(head)?.[1];
  if (boundary) {
    return bodyOf(body.split(`--${boundary}\r\n`)[1] ?? "");
  }
  const coding = /content-transfer-encoding:\s*(\S+)/i.exec(head)?.[1]?.toLowerCase();
  return coding === "base64" ? Buffer.from(body, "base64").toString("utf8") : coding === "quoted-printable" ? quoted(body) : body;
}

/** Takes every mail and keeps it. */
export async function startMailServer() {
  const mails: Mail[] = [];
  const sockets = new Set<Socket>();
  const server = createServer((socket) => {
    sockets.add(socket);
    socket.on("close", () => sockets.delete(socket)).on("error", () => socket.destroy());
    socket.setEncoding("latin1");
    let waiting = "";
    let data = false;
    let to: string[] = [];
    const say = (line: string) => socket.write(`${line}\r\n`);
    say("220 mail.test ESMTP");
    socket.on("data", (chunk: string) => {
      waiting += chunk;
      for (;;) {
        const end = waiting.indexOf(data ? "\r\n.\r\n" : "\r\n");
        if (end < 0) return;
        const part = waiting.slice(0, end);
        waiting = waiting.slice(end + (data ? 5 : 2));
        if (data) {
          const raw = Buffer.from(part.replace(/\r\n\.\./g, "\r\n."), "latin1").toString("utf8");
          const subject = /^subject:\s*(.*(?:\r\n[ \t].*)*)/im.exec(raw)?.[1] ?? "";
          mails.push({ to, subject: words(subject.replace(/\r\n[ \t]+/g, " ")), text: bodyOf(raw) });
          data = false;
          to = [];
          say("250 kept");
          continue;
        }
        const command = part.toUpperCase();
        if (command.startsWith("EHLO")) say("250-mail.test\r\n250 8BITMIME");
        else if (command.startsWith("RCPT")) {
          to.push(/<([^>]*)>/.exec(part)?.[1] ?? "");
          say("250 ok");
        } else if (command === "DATA") {
          data = true;
          say("354 go on");
        } else if (command === "QUIT") {
          say("221 bye");
          socket.end();
        } else say("250 ok");
      }
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  return {
    port: (server.address() as AddressInfo).port,
    mails,
    to: (address: string) => mails.filter((mail) => mail.to.includes(address)),
    close: () => {
      for (const socket of sockets) socket.destroy();
      return new Promise((resolve) => server.close(resolve));
    }
  };
}

export type MailServer = Awaited<ReturnType<typeof startMailServer>>;
