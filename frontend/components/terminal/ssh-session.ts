import { endReason, openSocket } from "./connection";

export interface Credentials {
  username: string;
  password: string;
  privateKey: string;
}

export interface HostKey {
  algorithm: string;
  fingerprint: string;
}

export interface Prompt {
  text: string;
  questions: Array<{ text: string; echo: boolean }>;
}

export interface SshEvents {
  onConnected: () => void;
  /** `done` has to be called once the bytes are on the screen. */
  onOutput: (data: Uint8Array, done: () => void) => void;
  onHostKey: (key: HostKey) => void;
  onPrompt: (prompt: Prompt) => void;
  onEnd: (reason: string) => void;
}

const CHUNK = 32 * 1024;
const REPORT = 64 * 1024;

export type SshSession = ReturnType<typeof openSsh>;

export function openSsh(credentials: Credentials, size: { cols: number; rows: number }, events: SshEvents, socket = openSocket()) {
  const encoder = new TextEncoder();
  let shown = 0;
  let closing = false;
  const say = (message: Record<string, unknown>) => {
    if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify(message));
  };

  socket.onopen = () => {
    const { username, password, privateKey } = credentials;
    say({ type: "start", username, password, private_key: privateKey, ...size });
  };
  socket.onmessage = ({ data }) => {
    if (typeof data !== "string") {
      const bytes = new Uint8Array(data);
      events.onOutput(bytes, () => {
        shown += bytes.length;
        if (shown < REPORT) return;
        say({ type: "shown", bytes: shown });
        shown = 0;
      });
      return;
    }
    const message = JSON.parse(data);
    if (message.type === "connected") events.onConnected();
    if (message.type === "host_key") events.onHostKey(message);
    if (message.type === "prompt") events.onPrompt({ text: message.text ?? "", questions: message.questions ?? [] });
  };
  socket.onclose = (event) => {
    if (closing) events.onEnd("closed");
    else void endReason(event).then(events.onEnd);
  };

  const sendBytes = (bytes: Uint8Array<ArrayBuffer>) => {
    if (socket.readyState !== WebSocket.OPEN) return;
    for (let start = 0; start < bytes.length; start += CHUNK) socket.send(bytes.slice(start, start + CHUNK));
  };

  return {
    type: (text: string) => sendBytes(encoder.encode(text)),
    /** Mouse reports of old programs are bytes, not text. */
    typeBinary: (text: string) => sendBytes(Uint8Array.from(text, (char) => char.charCodeAt(0) & 0xff)),
    resize: (cols: number, rows: number) => say({ type: "resize", cols, rows }),
    trust: (yes: boolean) => say({ type: "host_key", trust: yes }),
    answer: (answers: string[]) => say({ type: "answers", answers }),
    close: () => {
      closing = true;
      socket.close();
    }
  };
}
