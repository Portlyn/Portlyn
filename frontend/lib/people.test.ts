import { describe, expect, it } from "vitest";

import { invitationName, throughText, type UserService } from "@/lib/people";

const service: UserService = {
  id: 1,
  name: "Photos",
  hostname: "photos.example.com",
  path: "/",
  target_url: "",
  enabled: true,
  through: "",
  groups: [],
  service_group: "",
  direct: false,
  can_be_direct: true
};

describe("people", () => {
  it("says why somebody gets in", () => {
    expect(throughText(service, "viewer")).toBe("No access");
    expect(throughText({ ...service, through: "role" }, "admin")).toBe("As an admin");
    expect(throughText({ ...service, through: "group", groups: ["Family", "Friends"] }, "viewer")).toBe("Through Family, Friends");
    expect(throughText({ ...service, through: "direct", service_group: "Media", enabled: false }, "viewer")).toBe("Directly, set in Media, paused");
  });

  it("names an invitation after what is known", () => {
    expect(invitationName({ name: "", email: "lena@example.com" })).toBe("lena@example.com");
    expect(invitationName({ name: "Lena", email: "lena@example.com" })).toBe("Lena");
  });
});
