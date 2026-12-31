import { afterEach, describe, expect, it, vi } from "vitest";

import { endOf, endText, guestsOf, type JoinLink, portsOfServer, showTicket } from "@/lib/join";
import type { PortForward } from "@/lib/types";

const link = (over: Partial<JoinLink>): JoinLink => ({
  id: 1,
  name: "Friends",
  active: true,
  expires_at: null,
  port_forward_ids: [1],
  guests: [],
  created_at: "",
  ...over
});

const guest = (allowed: boolean) => ({ id: 1, name: "Tom", addresses: [], allowed, joined_at: "", seen_at: "" });

const port = (over: Partial<PortForward>) =>
  ({ id: 1, game: "ark-evolved", hostname: "", target_host: "10.0.0.5", node_id: null, ...over }) as PortForward;

describe("endOf", () => {
  const local = (day: number, hour: number) => new Date(2027, 0, day, hour, 0, 0);

  it("lets tonight end at six in the morning", () => {
    expect(endOf("tonight", local(1, 20))).toBe(local(2, 6).toISOString());
    expect(endOf("tonight", local(2, 1))).toBe(local(2, 6).toISOString());
  });

  it("does not end right away early in the morning", () => {
    expect(endOf("tonight", local(2, 5))).toBe(local(3, 6).toISOString());
  });

  it("knows a week and no end", () => {
    expect(endOf("week", local(1, 20))).toBe(local(8, 20).toISOString());
    expect(endOf("always")).toBeNull();
  });
});

it("says how long a link works", () => {
  expect(endText(link({}))).toBe("No end");
  expect(endText(link({ active: false, expires_at: "2027-01-01T00:00:00Z" }))).toBe("Ended");
  expect(endText(link({ expires_at: "2027-01-01T00:00:00Z" }))).toMatch(/^Until /);
});

it("counts friends that get in", () => {
  const links = [
    link({ guests: [guest(true), guest(false)] }),
    link({ guests: [guest(true)] }),
    link({ guests: [guest(true)], active: false }),
    link({ guests: [guest(true)], port_forward_ids: [2] })
  ];
  expect(guestsOf({ id: 1 }, links)).toBe(2);
});

it("finds all ports of one game server", () => {
  const all = [port({}), port({ id: 2 }), port({ id: 3, target_host: "10.0.0.6" }), port({ id: 4, game: "" }), port({ id: 5, node_id: 1 })];
  expect(portsOfServer(all[0], all)).toEqual([1, 2]);
  expect(portsOfServer(all[3], all)).toEqual([4]);
  const shared = [port({ hostname: "a.example.com" }), port({ id: 2, hostname: "b.example.com" })];
  expect(portsOfServer(shared[0], shared)).toEqual([1]);
});

describe("showTicket", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("asks the port as a TURN server and closes the connection", async () => {
    const close = vi.fn();
    const made: RTCConfiguration[] = [];
    class Peer {
      iceGatheringState = "new";
      onicegatheringstatechange: (() => void) | null = null;
      close = close;
      createDataChannel = vi.fn();
      constructor(config: RTCConfiguration) {
        made.push(config);
      }
      async setLocalDescription() {
        this.iceGatheringState = "complete";
        this.onicegatheringstatechange?.();
      }
    }
    vi.stubGlobal("RTCPeerConnection", Peer);
    await showTicket({ url: "turn:203.0.113.1:25565?transport=tcp", ticket: "abc" });
    expect(made[0]).toMatchObject({ iceServers: [{ urls: "turn:203.0.113.1:25565?transport=tcp", username: "abc" }], iceTransportPolicy: "relay" });
    expect(close).toHaveBeenCalled();
  });

  it("does nothing without WebRTC", async () => {
    vi.stubGlobal("RTCPeerConnection", undefined);
    await expect(showTicket({ url: "turn:x", ticket: "abc" })).resolves.toBeUndefined();
  });
});
