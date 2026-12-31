import { describe, expect, it } from "vitest";

import { parseIPAddress, publicAddressOf } from "@/lib/addresses";

describe("parseIPAddress", () => {
  it("takes single addresses only", () => {
    expect(parseIPAddress(" 203.0.113.5 ")).toEqual({ value: "203.0.113.5" });
    expect(parseIPAddress("2001:DB8::5")).toEqual({ value: "2001:db8::5" });
    for (const wrong of ["", "203.0.113", "203.0.113.256", "203.0.113.0/24", "example.com", "home"]) {
      expect(parseIPAddress(wrong)).toHaveProperty("error");
    }
  });
});

describe("publicAddressOf", () => {
  it("leaves out names and local addresses", () => {
    expect(publicAddressOf("203.0.113.5")).toBe("203.0.113.5");
    for (const host of ["localhost", "example.com", "127.0.0.1", "10.1.2.3", "172.20.0.2", "192.168.1.4", "100.64.0.9"]) {
      expect(publicAddressOf(host)).toBe("");
    }
  });
});
