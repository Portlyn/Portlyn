import { describe, expect, it } from "vitest";

import { splitPem } from "@/components/certificates/pem";

const block = (kind: string, body: string) => `-----BEGIN ${kind}-----\n${body}\n-----END ${kind}-----`;

describe("splitPem", () => {
  it("takes one file with everything apart", () => {
    const key = block("EC PRIVATE KEY", "k");
    const text = [block("EC PARAMETERS", "p"), key, block("CERTIFICATE", "leaf"), "notes", block("CERTIFICATE", "chain")].join("\n");
    expect(splitPem(text)).toEqual({
      certificate_pem: `${block("CERTIFICATE", "leaf")}\n${block("CERTIFICATE", "chain")}`,
      private_key_pem: key
    });
  });

  it("finds nothing in another file", () => {
    expect(splitPem("hello")).toEqual({ certificate_pem: "", private_key_pem: "" });
  });
});
