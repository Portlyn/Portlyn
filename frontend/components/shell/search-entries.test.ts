import { describe, expect, it } from "vitest";

import { find, knownEntries, pageEntries } from "@/components/shell/search-entries";
import type { Service } from "@/lib/types";

const service = (id: number, name: string, subdomain: string, target: string) =>
  ({ id, name, subdomain, domain: { name: "example.com" }, target_url: target }) as Service;

const groups = [
  ...knownEntries({ services: [service(1, "Photos", "photos", "http://10.0.0.5:2283"), service(2, "Family photos", "family", "http://10.0.0.6")] }),
  pageEntries()
];
const labels = (query: string) => find(groups, query).flatMap((group) => group.items.map((item) => item.label));

describe("search", () => {
  it("puts names that start with the word first", () => {
    expect(labels("photos")).toEqual(["Photos", "Family photos"]);
  });

  it("finds a service by the address behind it", () => {
    expect(labels("2283")).toEqual(["Photos"]);
  });

  it("finds pages by other words", () => {
    expect(labels("backup")).toEqual(["System"]);
    expect(labels("smtp")).toEqual(["Email server"]);
    expect(labels("minecraft")).toEqual(["Ports"]);
  });

  it("needs every word", () => {
    expect(labels("photos family")).toEqual(["Family photos"]);
    expect(labels("photos nothing")).toEqual([]);
  });

  it("leaves out empty groups", () => {
    expect(find(groups, "").map((group) => group.label)).toEqual(["Services", "Pages"]);
  });
});
