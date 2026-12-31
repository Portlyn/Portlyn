import { describe, expect, it } from "vitest";

import { domainUse } from "@/components/domains/domain-use";

const domain = { id: 1 };
const certificate = (primary_domain: string, imported = false) => ({ domain_id: 1, primary_domain, imported });

describe("deleting a domain", () => {
  it("takes the certificates of the hub along", () => {
    expect(domainUse(domain, [{ domain_id: 2 }], [certificate("example.com")])).toEqual({ usedBy: "", goesAlong: "The certificate for example.com" });
    expect(domainUse(domain, [], ["a", "b", "c", "d"].map((name) => certificate(name))).goesAlong).toBe("Its 4 certificates");
  });

  it("waits for services and uploaded certificates", () => {
    expect(domainUse(domain, [{ domain_id: 1 }], [certificate("example.com", true)]).usedBy).toBe("1 service and 1 uploaded certificate");
  });
});
