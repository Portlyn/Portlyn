import { describe, expect, it } from "vitest";

import { joinSources, methodsFor, operatorsIn, placeName, requestsOf, ruleSentence, splitSources } from "@/lib/places";
import type { AccessRule } from "@/lib/types";

const names = { networks: new Map([[3, "Home"]]), operators: new Map([[3320, "Deutsche Telekom AG"]]) };
const rule = (change: Partial<AccessRule>): AccessRule => ({ name: "", action: "allow", sources: [], paths: [], ...change });

it("names what a list refers to", () => {
  expect(["network:3", "network:9", "country:DE", "as:3320", "as:1", "2001:db8::1"].map((value) => placeName(value, names))).toEqual([
    "Home",
    "Network 9",
    "Germany",
    "Deutsche Telekom AG (AS3320)",
    "AS1",
    "2001:db8::1"
  ]);
});

it("keeps places and exceptions apart", () => {
  const sources = ["network:3", "!country:DE", "10.0.0.0/8"];
  const { from, except } = splitSources(sources);
  expect(from).toEqual(["network:3", "10.0.0.0/8"]);
  expect(except).toEqual(["country:DE"]);
  expect(joinSources(from, except)).toEqual(["network:3", "10.0.0.0/8", "!country:DE"]);
  expect(operatorsIn([rule({ sources: ["as:3320", "!as:64500", "as:3320", "network:3"] })])).toEqual([3320, 64500]);
});

describe("requests", () => {
  it("reads methods as reading or changes", () => {
    expect(requestsOf({})).toBe("any");
    expect(requestsOf({ methods: ["OPTIONS", "GET", "HEAD"] })).toBe("read");
    expect(requestsOf({ methods: ["DELETE", "PATCH", "POST", "PUT"] })).toBe("change");
    expect(requestsOf({ methods: ["GET"] })).toBe("own");
  });

  it("keeps a list of its own", () => {
    expect(methodsFor("own", { methods: ["DELETE"] })).toEqual(["DELETE"]);
    expect(methodsFor("any", { methods: ["DELETE"] })).toEqual([]);
  });
});

it("reads like a sentence", () => {
  const sentences: Array<[Partial<AccessRule>, string]> = [
    [{ sources: ["network:3"] }, "Let in visitors from Home"],
    [{ action: "deny", sources: ["!country:DE"], paths: ["/admin"] }, "Refuse everyone except from Germany on /admin"],
    [{ action: "authenticate", paths: ["/a", "/b"], methods: ["POST", "PUT", "PATCH", "DELETE"] }, "Ask everyone to sign in on /a or /b for changes"],
    [{ action: "authenticate", sources: ["network:3", "!10.0.0.1"] }, "Ask visitors from Home, except from 10.0.0.1, to sign in"],
    [
      { sources: ["network:3", "country:DE", "!as:3320"], methods: ["GET"] },
      "Let in visitors from Home or Germany, except from Deutsche Telekom AG (AS3320) for GET"
    ]
  ];
  for (const [change, text] of sentences) {
    expect(ruleSentence(rule(change), names)).toBe(text);
  }
});

it("shortens long lists of paths", () => {
  const paths = ["/a", "/b", "/c", "/d", "/e", "/f", "/g"];
  expect(ruleSentence(rule({ paths }), names)).toBe("Let in everyone on /a, /b, /c, /d or 3 more");
  expect(ruleSentence(rule({ paths: paths.slice(0, 2) }), names)).toBe("Let in everyone on /a or /b");
});
