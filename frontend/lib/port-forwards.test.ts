import { describe, expect, it } from "vitest";

import { draftFrom, formatBytes, formatPortRange, parsePortRange, payloadFrom, portPresets } from "@/lib/port-forwards";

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

  it("clears the node only on edits", () => {
    expect(payloadFrom(draft, false)).not.toHaveProperty("clear_node_id");
    expect(payloadFrom(draft, true)?.clear_node_id).toBe(true);
    expect(payloadFrom({ ...draft, nodeID: "3" }, true)).toMatchObject({ node_id: 3 });
  });

  it("drops the proxy header for udp", () => {
    expect(payloadFrom({ ...draft, protocol: "udp", proxyProtocol: true }, false)?.proxy_protocol).toBe(false);
  });

  it("rejects bad ports", () => {
    expect(payloadFrom({ ...draft, ports: "x" }, false)).toBeNull();
    expect(payloadFrom({ ...draft, targetPort: "1-2" }, false)).toBeNull();
  });
});

it("ships only valid presets", () => {
  for (const preset of portPresets) {
    expect(parsePortRange(preset.ports), preset.label).not.toBeNull();
  }
});

it("formats traffic", () => {
  expect(formatBytes(0)).toBe("0 B");
  expect(formatBytes(1500)).toBe("1.5 KB");
  expect(formatBytes(250_000_000)).toBe("250 MB");
});
