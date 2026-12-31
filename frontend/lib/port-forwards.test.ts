import { describe, expect, it } from "vitest";

import type { Game } from "@/lib/games";
import { draftFrom, formatBytes, formatPortRange, parsePortRange, payloadFrom, payloadsFrom } from "@/lib/port-forwards";

describe("parsePortRange", () => {
  it("reads single ports and ranges", () => {
    expect(parsePortRange("25565")).toEqual({ start: 25565, count: 1 });
    expect(parsePortRange(" 2456 - 2458 ")).toEqual({ start: 2456, count: 3 });
  });

  it("rejects anything else", () => {
    for (const raw of ["", "0", "65536", "20-10", "1-101", "80,443", "http", "-5"]) {
      expect(parsePortRange(raw), raw).toBeNull();
    }
  });

  it("round trips with formatPortRange", () => {
    expect(formatPortRange(2456, 3)).toBe("2456-2458");
    expect(formatPortRange(80, 1)).toBe("80");
  });
});

describe("payloadFrom", () => {
  const draft = { ...draftFrom(), name: " game ", ports: "2456-2457", targetHost: " 192.168.1.5 " };

  it("defaults the target port", () => {
    expect(payloadFrom(draft, false)).toMatchObject({
      name: "game",
      listen_port: 2456,
      port_count: 2,
      target_host: "192.168.1.5",
      target_port: 2456
    });
  });

  it("leaves a port alone that a link may have closed since", () => {
    expect(payloadFrom(draft, true)?.join_required).toBeUndefined();
    expect(payloadFrom({ ...draft, joinRequired: false }, true)?.join_required).toBe(false);
  });

  it("clears the node only on edits", () => {
    expect(payloadFrom(draft, false)).not.toHaveProperty("clear_node_id");
    expect(payloadFrom(draft, true)?.clear_node_id).toBe(true);
    expect(payloadFrom({ ...draft, nodeID: "3" }, true)).toMatchObject({ node_id: 3 });
  });

  it("drops the proxy header for udp", () => {
    expect(payloadFrom({ ...draft, protocol: "udp", proxyProtocol: "1" }, false)?.proxy_protocol).toBe(false);
    expect(payloadFrom({ ...draft, proxyProtocol: "1" }, false)).toMatchObject({ proxy_protocol: true, proxy_protocol_version: 1 });
  });

  it("sends a host name for Minecraft only", () => {
    expect(payloadFrom({ ...draft, game: "minecraft-java", hostname: " mc.example.com " }, false)?.hostname).toBe("mc.example.com");
    expect(payloadFrom({ ...draft, game: "terraria", hostname: "mc.example.com" }, false)?.hostname).toBe("");
  });

  it("rejects bad ports", () => {
    expect(payloadFrom({ ...draft, ports: "x" }, false)).toBeNull();
    expect(payloadFrom({ ...draft, targetPort: "1-2" }, false)).toBeNull();
  });
});

describe("payloadsFrom", () => {
  const games: Game[] = [
    {
      id: "satisfactory",
      name: "Satisfactory",
      port_optional: false,
      ports: [
        { protocol: "tcp+udp", first: 7777, count: 1 },
        { protocol: "tcp", first: 8888, count: 1 }
      ]
    }
  ];
  const draft = { ...draftFrom(), name: "Factory", ports: "7777", protocol: "tcp+udp" as const, targetHost: "10.0.0.5", game: "satisfactory" };

  it("opens all ports of a new game server", () => {
    expect(payloadsFrom(draft, games, false)).toMatchObject([
      { name: "Factory", protocol: "tcp+udp", listen_port: 7777 },
      { name: "Factory 8888", protocol: "tcp", listen_port: 8888, target_port: 8888, target_host: "10.0.0.5", game: "satisfactory" }
    ]);
  });

  it("changes only one port on edits", () => {
    expect(payloadsFrom(draft, games, true)).toHaveLength(1);
    expect(payloadsFrom({ ...draft, ports: "x" }, games, false)).toBeNull();
  });
});

it("formats traffic", () => {
  expect(formatBytes(0)).toBe("0 B");
  expect(formatBytes(1500)).toBe("1.5 KB");
  expect(formatBytes(250_000_000)).toBe("250 MB");
});
