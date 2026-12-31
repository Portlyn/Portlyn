import { describe, expect, it } from "vitest";

import { changeTitle, fieldText, fileOf, type SetupFile } from "./setup-file";

const setup: SetupFile = { file: "home.yaml", notes: [], entries: { services: [3] }, settings: [] };

describe("setup file", () => {
  it("names the file only for its own entries", () => {
    expect(fileOf(setup, "services", 3)).toBe("home.yaml");
    expect(fileOf(setup, "services", 4)).toBeUndefined();
    expect(fileOf(setup, "domains", 3)).toBeUndefined();
    expect(fileOf(null, "services", 3)).toBeUndefined();
  });

  it("says changes in words", () => {
    expect(changeTitle({ action: "create", section: "services", kind: "service", name: "Films" })).toBe("New service Films");
    expect(fieldText({ name: "target_url", from: "http://a", to: "http://b" })).toBe("target url: http://b instead of http://a");
    expect(fieldText({ name: "node", from: "nas" })).toBe("node: no longer nas");
    expect(fieldText({ name: "access_method_config.pin", secret: true })).toBe("access method config, pin: new secret");
  });
});
