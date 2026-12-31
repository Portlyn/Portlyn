import { describe, expect, it } from "vitest";

import { nameState, openNames } from "@/components/domains/name-state";
import type { DomainDNS, NameState } from "@/lib/types";

describe("where a name leads", () => {
  it("names the other address", () => {
    expect(nameState("elsewhere", ["203.0.113.9", "203.0.113.10"])).toEqual({ tone: "bad", text: "Points to 203.0.113.9", short: "Points elsewhere" });
    expect(nameState("here", ["203.0.113.5"]).text).toBe("Points here");
    expect(nameState("cloudflare", []).tone).toBe("ok");
  });

  it("asks only for records that are wrong", () => {
    const names = (["here", "missing", "cloudflare", "elsewhere", "unknown", "private"] as NameState[]).map((state) => ({
      name: state,
      state,
      addresses: [],
      reached: false,
      needed: false
    }));
    expect(openNames({ names } as unknown as DomainDNS).map((item) => item.name)).toEqual(["missing", "elsewhere", "private"]);
  });
});
