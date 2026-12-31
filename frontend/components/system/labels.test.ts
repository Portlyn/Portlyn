import { describe, expect, it } from "vitest";

import { durationLabel, listenLabel, nameList } from "@/components/system/labels";

describe("system labels", () => {
  it("picks the largest unit that fits evenly", () => {
    expect([2_592_000, 86_400, 1800, 90, 1].map(durationLabel)).toEqual(["30 days", "1 day", "30 minutes", "90 seconds", "1 second"]);
    expect(durationLabel(0)).toBe("Not set");
  });

  it("names ports and providers", () => {
    expect(listenLabel(":8080")).toBe("Port 8080");
    expect(listenLabel("127.0.0.1:8080")).toBe("127.0.0.1:8080");
    expect(listenLabel("")).toBe("Off");
    expect(nameList(["http-01", "other"])).toBe("HTTP, other");
    expect(nameList([])).toBe("None");
  });
});
