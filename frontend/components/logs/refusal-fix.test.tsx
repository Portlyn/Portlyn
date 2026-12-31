import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { RefusalFix } from "@/components/logs/refusal-fix";
import { requestResult } from "@/components/logs/request-result";
import type { AccessLogEntry } from "@/lib/types";

const entry = {
  outcome: "denied",
  reason: "country_not_allowed",
  status: 403,
  remote_addr: "203.0.113.7",
  country: "FR",
  service_id: 4
} as AccessLogEntry;

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("lets the country of a refused visitor in with one click", async () => {
  let service: Record<string, unknown> = { id: 4, ip_allowlist: [], ip_blocklist: [], allowed_countries: ["DE"], blocked_countries: [], blocked_asns: [3320] };
  const sent: unknown[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string, init: RequestInit = {}) => {
      expect(path).toBe("/api/v1/services/4");
      if (init.method === "PATCH") {
        const change = JSON.parse(String(init.body));
        sent.push(change);
        service = { ...service, ...change };
      }
      return new Response(JSON.stringify(service));
    })
  );
  expect(requestResult(entry)).toBe("Refused, France is not in the allowed countries");
  await act(async () => {
    render(<RefusalFix entry={entry} />);
  });
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Allow France" }));
  });
  expect(sent).toEqual([{ allowed_countries: ["DE", "FR"] }]);
  expect(screen.queryByRole("button")).toBeNull();
});

it("leads to the settings when the database is missing", () => {
  render(<RefusalFix entry={{ ...entry, reason: "no_country_database" }} />);
  expect(screen.getByRole("link", { name: "Open settings" })).toHaveAttribute("href", "/settings?area=network");
});
