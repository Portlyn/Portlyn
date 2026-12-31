import { describe, expect, it } from "vitest";

import { findingsOf, resultOf } from "@/components/exposure/findings";
import type { ExposureReport } from "@/lib/types";

const codes = (...findings: string[]) => findingsOf({ findings } as ExposureReport);

describe("findingsOf", () => {
  it("puts the worst first", () => {
    const findings = codes("csp_missing", "http_not_redirecting_https", "dns_not_resolvable");
    expect(findings.map((entry) => entry.code)).toEqual(["dns_not_resolvable", "http_not_redirecting_https", "csp_missing"]);
    expect(resultOf(findings).tone).toBe("bad");
  });

  it("says nothing about headers of a page that did not answer", () => {
    expect(codes("https_unreachable", "hsts_missing", "csp_missing", "x_frame_options_missing")).toHaveLength(1);
  });

  it("keeps findings it does not know", () => {
    expect(codes("new_finding")[0].label).toBe("new finding");
    expect(resultOf(codes("csp_missing")).label).toBe("Good");
  });
});
