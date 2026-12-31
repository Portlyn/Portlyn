import { describe, expect, it } from "vitest";

import { portState } from "@/components/ports/port-columns";
import type { JoinLink } from "@/lib/join";
import type { PortForward, PortForwardStatus } from "@/lib/types";

const port = (status: Partial<PortForwardStatus>, over: Partial<PortForward> = {}) =>
  ({
    id: 1,
    join_required: false,
    ip_allowlist: [],
    status: { state: "listening", active: 0, total: 0, denied: 0, rx_bytes: 0, tx_bytes: 0, ...status },
    ...over
  }) as unknown as PortForward;

const links = [{ active: true, port_forward_ids: [1], guests: [{ allowed: true }] }] as unknown as JoinLink[];

describe("portState", () => {
  it("names what is wrong first", () => {
    expect(portState(port({}), [])).toEqual({ tone: "ok", label: "Open" });
    expect(portState(port({ state: "error", error: "target refused the connection", unpublished: ["1:1"] }), []).label).toBe("target refused the connection");
    expect(portState(port({ unpublished: ["25565:25565"] }), [])).toEqual({ tone: "bad", label: "Not published in Docker" });
    expect(portState(port({ state: "disabled" }), []).label).toBe("Paused");
  });

  it("tells who may use a port with a link", () => {
    const closed = { join_required: true };
    expect(portState(port({}, closed), []).label).toBe("Nobody joined yet");
    expect(portState(port({}, closed), links).label).toBe("Open for 1 friend");
    expect(portState(port({}, closed), [...links, ...links]).label).toBe("Open for 2 friends");
    expect(portState(port({}, { ...closed, ip_allowlist: ["10.0.0.0/8"] }), []).label).toBe("Open for allowed networks");
  });
});
