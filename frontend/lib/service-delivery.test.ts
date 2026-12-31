import { describe, expect, it } from "vitest";

import { headerProblem, localInput, redirectTarget, wholeNumber } from "@/lib/service-delivery";

const rule = (name: string, value = "a", patch = {}) => ({ name, value, remove: false, ...patch });

describe("headers", () => {
  it("accepts what the hub accepts", () => {
    expect(headerProblem(rule("X-Theme", "{host}"), [], true)).toEqual({});
    expect(headerProblem(rule("Host", "nas.lan"), [], true)).toEqual({});
    expect(headerProblem(rule("Server", "", { remove: true }), [], false)).toEqual({});
    expect(headerProblem(rule("X-Api-Key", "", { hidden: true }), [], true)).toEqual({});
    expect(headerProblem(rule("Report-To", '{"group":"default"}'), [], false)).toEqual({});
  });

  it("refuses what the hub refuses", () => {
    for (const name of ["", "X Theme", "x_portlyn_user_email", "Transfer-Encoding"]) {
      expect(headerProblem(rule(name), [], true)).toHaveProperty("name");
    }
    expect(headerProblem(rule("Host"), [], false)).toHaveProperty("name");
    expect(headerProblem(rule("x-theme"), [rule("X_Theme")], true)).toHaveProperty("name");
    expect(headerProblem(rule("X-Theme", " "), [], true)).toHaveProperty("value");
    expect(headerProblem(rule("X-Theme", "{user}"), [], true)).toHaveProperty("value");
  });
});

describe("numbers and addresses", () => {
  it("reads limits", () => {
    expect([wholeNumber("", 10), wholeNumber("7", 10), wholeNumber("11", 10), wholeNumber("1.5", 10), wholeNumber("x", 10)]).toEqual([0, 7, null, null, null]);
  });

  it("completes the address of a redirect", () => {
    expect(redirectTarget("example.com", "old.example.com")).toEqual({ value: "https://example.com" });
    expect(redirectTarget("http://example.com/a?b=1", "old.example.com")).toEqual({ value: "http://example.com/a?b=1" });
    for (const text of ["", "ftp://example.com", "https://a@example.com", "two words", "OLD.example.com/new"]) {
      expect(redirectTarget(text, "old.example.com")).toHaveProperty("error");
    }
    expect(redirectTarget("example.com/new", "example.com", "/old")).toEqual({ value: "https://example.com/new" });
    expect(redirectTarget("example.com/old/page", "example.com", "/old")).toHaveProperty("error");
  });

  it("shows a time in the zone of the browser", () => {
    expect(new Date(localInput("2027-01-02T03:04:00Z")).toISOString()).toBe("2027-01-02T03:04:00.000Z");
    expect(localInput(null)).toBe("");
  });
});
