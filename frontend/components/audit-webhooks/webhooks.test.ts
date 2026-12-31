import { describe, expect, it } from "vitest";

import { eventLabels, eventsOf, eventSummary, topicOf } from "@/components/audit-webhooks/webhooks";

describe("webhook topics", () => {
  it("reads and writes the same topic", () => {
    for (const topic of ["outages", "usual", "all"] as const) {
      expect(topicOf(eventsOf(topic, []))).toBe(topic);
    }
    expect(topicOf(["login_failed"])).toBe("own");
    expect(eventsOf("own", ["login_failed"])).toEqual(["login_failed"]);
  });

  it("counts only outages as outages", () => {
    expect(eventsOf("outages", [])).toContain("service_down");
    expect(eventsOf("outages", []).map((event) => eventLabels[event])).not.toContain(undefined);
    expect(eventsOf("outages", [])).not.toContain("login_succeeded");
  });

  it("sums up long lists", () => {
    expect(eventSummary(["*"])).toBe("Everything");
    expect(eventSummary(["login_failed", "something_new"])).toBe("Failed sign-in, something_new");
    expect(eventSummary(["create", "update", "delete"])).toBe("3 events");
    expect(eventSummary([])).toBe("Outages, sign-ins and changes");
  });
});
