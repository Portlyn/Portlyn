import { describe, expect, it } from "vitest";

import { homeFor, sectionOf, sections, sectionsFor } from "@/lib/navigation";

describe("navigation", () => {
  it("finds the section of nested and slashed paths", () => {
    expect(sectionOf("/services/detail/")?.label).toBe("Services");
    expect(sectionOf("/service-groups")?.label).toBe("Services");
    expect(sectionOf("/certificates")?.label).toBe("Domains");
    expect(sectionOf("/security")).toBeUndefined();
  });

  it("lists every page once", () => {
    const hrefs = sections.flatMap((section) => section.pages.map((page) => page.href));
    expect(new Set(hrefs).size).toBe(hrefs.length);
  });

  it("limits viewers to services", () => {
    expect(sectionsFor("viewer").map((section) => section.label)).toEqual(["Services"]);
    expect(homeFor("viewer")).toBe("/services");
    expect(homeFor("admin")).toBe("/overview");
  });

  it("fits the phone bar", () => {
    expect(sections.filter((section) => section.phone)).toHaveLength(4);
  });
});
