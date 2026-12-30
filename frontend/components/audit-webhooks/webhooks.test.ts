import { describe, expect, it } from "vitest";

import { chooseEvents, eventSummary } from "@/components/audit-webhooks/webhooks";

describe("webhook events", () => {
  it("keeps all events and single events apart", () => {
    expect(chooseEvents(["*"], ["*", "create"])).toEqual(["create"]);
    expect(chooseEvents(["create", "delete"], ["create", "delete", "*"])).toEqual(["*"]);
    expect(chooseEvents(["create"], [])).toEqual([]);
  });

  it("sums up long lists", () => {
    expect(eventSummary(["*"])).toBe("All events");
    expect(eventSummary(["login_failed", "something_new"])).toBe("Failed login, something_new");
    expect(eventSummary(["create", "update", "delete"])).toBe("3 events");
    expect(eventSummary([])).toBe("Logins, changes and alerts");
  });
});
