import { describe, expect, it } from "vitest";

import { configFileName } from "@/components/devices/config-file";

describe("configFileName", () => {
  it("stays importable in WireGuard", () => {
    expect(configFileName("Phone Lena")).toBe("Phone-Lena.conf");
    expect(configFileName("Müllers großes Tablet")).toBe("Mullers-gro-es.conf");
    expect(configFileName("  ")).toBe("portlyn.conf");
    expect(configFileName("../../etc")).toBe("etc.conf");
  });
});
