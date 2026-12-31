import { afterEach, describe, expect, it, vi } from "vitest";

import { endingOf, endReason } from "./connection";
import { openSsh } from "./ssh-session";

function fakeSocket() {
  const sent: Array<string | Uint8Array> = [];
  const socket = { readyState: 1, send: (data: string | Uint8Array) => sent.push(data), close: vi.fn() } as unknown as WebSocket;
  return { socket, sent };
}

const events = () => ({ onConnected: vi.fn(), onOutput: vi.fn(), onHostKey: vi.fn(), onPrompt: vi.fn(), onEnd: vi.fn() });
const credentials = { username: "root", password: "secret", privateKey: "" };

afterEach(() => vi.unstubAllGlobals());

describe("SSH session", () => {
  it("signs in, types and reports what was shown", () => {
    const { socket, sent } = fakeSocket();
    const seen = events();
    seen.onOutput.mockImplementation((_data, done) => done());
    const session = openSsh(credentials, { cols: 80, rows: 24 }, seen, socket);
    socket.onopen?.(new Event("open"));
    expect(JSON.parse(sent[0] as string)).toMatchObject({ type: "start", username: "root", password: "secret", cols: 80 });

    socket.onmessage?.(new MessageEvent("message", { data: new ArrayBuffer(10) }));
    expect(sent).toHaveLength(1);
    socket.onmessage?.(new MessageEvent("message", { data: new ArrayBuffer(64 * 1024) }));
    expect(JSON.parse(sent[1] as string)).toEqual({ type: "shown", bytes: 64 * 1024 + 10 });

    session.type("x".repeat(40_000));
    expect(sent.slice(2).map((part) => part.length)).toEqual([32 * 1024, 40_000 - 32 * 1024]);
  });

  it("knows why it ended", async () => {
    expect(await endReason({ code: 4000, reason: "idle" })).toBe("idle");
    vi.stubGlobal("fetch", async () => ({ ok: false, status: 401 }));
    expect(await endReason({ code: 1006, reason: "" })).toBe("access_removed");
    vi.stubGlobal("fetch", async () => {
      throw new TypeError("offline");
    });
    expect(await endReason({ code: 1006, reason: "" })).toBe("connection_lost");
  });

  it("tells a lockdown from access that is gone", () => {
    expect(endingOf("lockdown", "Box").text).toBe("A lockdown ended the session.");
  });

  it("only takes the password again after a lost connection", () => {
    expect(endingOf("connection_lost", "Box").resume).toBe(true);
    for (const reason of ["idle", "ended_by_admin", "login_failed", "something new"]) {
      expect(endingOf(reason, "Box").resume).toBeUndefined();
    }
  });
});
