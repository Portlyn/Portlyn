import { describe, expect, it } from "vitest";

import { draftFrom, payloadsFrom } from "@/lib/port-forwards";
import { startPageError, startPageFields, startPageOf } from "@/lib/start-page";

describe("start page of a port", () => {
  const some = { start_page: "some" as const, start_page_groups: [3], start_page_users: [1, 2] };

  it("keeps people and groups apart", () => {
    expect(startPageFields(startPageOf(some))).toEqual(some);
    expect(startPageFields({ ...startPageOf(some), mode: "everyone" })).toEqual({ start_page: "everyone", start_page_groups: [], start_page_users: [] });
  });

  it("is off for ports nobody asked for", () => {
    expect(startPageOf(null).mode).toBe("");
    expect(startPageOf({}).mode).toBe("");
  });

  it("does not take some people without any", () => {
    expect(startPageError({ mode: "some", members: [] })).not.toBeNull();
    expect(startPageError({ mode: "everyone", members: [] })).toBeNull();
  });

  it("only shows the port that players type", () => {
    const game = { id: "x", name: "X", port_optional: false, ports: [{ protocol: "udp" as const, first: 7777, count: 1 }, { protocol: "udp" as const, first: 27015, count: 1 }] };
    const payloads = payloadsFrom({ ...draftFrom(), name: "X", ports: "7777", targetHost: "10.0.0.2", game: "x", startPage: { mode: "everyone", members: [] } }, [game], false);
    expect(payloads?.map((item) => item.start_page)).toEqual(["everyone", ""]);
  });
});
