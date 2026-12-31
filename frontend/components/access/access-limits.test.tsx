import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { afterEach, expect, it, vi } from "vitest";

import { AccessLimits } from "@/components/access/access-limits";
import { ownRefusal } from "@/components/access/own-access";
import type { CountryDatabase } from "@/lib/country-database";
import { type Limits, limitsOf } from "@/lib/limits";

const requests: Array<[method: string, path: string, body: unknown]> = [];

function answer(answers: Record<string, (() => unknown) | undefined>) {
  requests.length = 0;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string, init: RequestInit = {}) => {
      const method = init.method ?? "GET";
      requests.push([method, path, init.body ? JSON.parse(String(init.body)) : null]);
      const found = answers[`${method} ${path.split("?")[0]}`];
      return new Response(JSON.stringify(found ? found() : {}), { status: found ? 200 : 404 });
    })
  );
}

const database = (more: Partial<CountryDatabase>): CountryDatabase => ({
  enabled: true,
  state: "ready",
  automatic: true,
  updating: false,
  source: "ip-location-db",
  operator_source: "ip-location-db",
  built_at: "2026-12-25T00:00:00Z",
  used_by: 0,
  ...more
});

let current: Limits;

function Host({ start }: { start: Limits }) {
  const [limits, setLimits] = useState(start);
  current = limits;
  return <AccessLimits limits={limits} onChange={(next) => setLimits((now) => ({ ...now, ...next }))} />;
}

async function show(state: Partial<CountryDatabase>, start = limitsOf()) {
  let now = database(state);
  answer({
    "GET /api/v1/settings/network": () => ({ country_database: now }),
    "PATCH /api/v1/settings/network": () => {
      now = database({});
      return {};
    },
    "GET /api/v1/geo/lookup": () => ({ ip: "203.0.113.7", network: "203.0.113.7", country: "FR" })
  });
  await act(async () => {
    render(<Host start={start} />);
  });
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("turns the database on where countries are chosen", async () => {
  await show({ enabled: false, state: "off" });
  expect(screen.queryByLabelText("Allowed countries")).toBeNull();
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Turn on" }));
  });
  expect(requests).toContainEqual(["PATCH", "/api/v1/settings/network", { country_database_enabled: true }]);
  await waitFor(() => expect(screen.getByLabelText("Allowed countries")).toBeInTheDocument());
  expect(screen.getByLabelText("Blocked network operators")).toBeInTheDocument();
});

it("keeps rules editable while the database is off", async () => {
  await show({ enabled: false, state: "off" }, limitsOf({ allowed_countries: ["DE"] }));
  expect(screen.getByText("Off, nobody gets in from the internet")).toBeInTheDocument();
  expect(screen.getByLabelText("Allowed countries")).toBeInTheDocument();
});

it("offers another try when loading failed", async () => {
  await show({ state: "failed", source: undefined, operator_source: undefined, error: "unreachable", error_host: "github.com" });
  expect(screen.getByText("Could not be loaded, github.com does not answer")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  expect(screen.queryByLabelText("Allowed countries")).toBeNull();
});

it("leaves operators out as long as no file names them", async () => {
  await show({ source: "file", automatic: false, operator_source: undefined });
  expect(screen.getByLabelText("Blocked countries")).toBeInTheDocument();
  expect(screen.queryByLabelText("Blocked network operators")).toBeNull();
});

it("adds the own network with one click", async () => {
  await show({}, limitsOf({ ip_allowlist: ["192.168.0.0/16"] }));
  fireEvent.click(screen.getByRole("button", { name: "This network (203.0.113.7)" }));
  expect(current.allowedIPs).toEqual(["192.168.0.0/16", "203.0.113.7"]);
  expect(screen.queryByRole("button", { name: /This network/ })).toBeNull();
});

it("warns before people shut themselves out", async () => {
  answer({
    "POST /api/v1/geo/check": () => {
      const { allowed_countries } = requests[requests.length - 1][2] as { allowed_countries: string[] };
      const refused = allowed_countries.length > 0 && !allowed_countries.includes("FR") ? "country_not_allowed" : undefined;
      return { ip: "203.0.113.7", country: "FR", refused };
    }
  });
  const wanted = limitsOf({ allowed_countries: ["DE"] });
  expect(await ownRefusal(limitsOf(), wanted)).toMatchObject({
    text: "Your address is 203.0.113.7, and France is not in the allowed countries."
  });
  expect(requests[0][2]).toMatchObject({ allowed_countries: ["DE"], blocked_asns: [] });
  const before = requests.length;
  expect(await ownRefusal(wanted, wanted)).toBeNull();
  expect(requests).toHaveLength(before);
  expect(await ownRefusal(limitsOf(), limitsOf({ allowed_countries: ["DE", "FR"] }))).toBeNull();
  expect(await ownRefusal(limitsOf({ allowed_countries: ["AT"] }), wanted)).toBeNull();
});
