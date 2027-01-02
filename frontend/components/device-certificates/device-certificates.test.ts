import { describe, expect, it } from "vitest";

import { fileFrom, phoneLink, throughProxy } from "@/components/device-certificates/device-certificates";
import type { AccessLogEntry } from "@/lib/types";

const entry = (next: Partial<AccessLogEntry>) => ({ remote_addr: "203.0.113.5", reason: "upstream", ...next }) as AccessLogEntry;

describe("device certificates", () => {
  it("notices a proxy in front", () => {
    expect(throughProxy([entry({}), entry({ peer_addr: "203.0.113.5" })])).toBe(false);
    expect(throughProxy([entry({}), entry({ peer_addr: "10.0.0.2" })])).toBe(true);
    expect(throughProxy([entry({ reason: "client_cert_behind_proxy" })])).toBe(true);
  });

  it("offers a phone only addresses it can open", () => {
    expect(phoneLink("https://portlyn.example.com/x")).toBe("https://portlyn.example.com/x");
    expect(phoneLink("http://localhost:3000/x")).toBeNull();
    expect(phoneLink("http://127.0.0.1/x")).toBeNull();
  });

  it("keeps the bytes of the file", async () => {
    expect(new Uint8Array(await fileFrom("MIIA/w==").arrayBuffer())).toEqual(new Uint8Array([48, 130, 0, 255]));
  });
});
