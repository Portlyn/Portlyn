import { expect, it } from "vitest";

import { type CountryDatabase, databaseState, needsCredit } from "@/lib/country-database";

const database = (more: Partial<CountryDatabase>): CountryDatabase => ({
  enabled: true,
  state: "ready",
  automatic: true,
  updating: false,
  source: "ip-location-db",
  built_at: "2026-12-25T01:12:24Z",
  used_by: 0,
  ...more
});
const text = (more: Partial<CountryDatabase>) => databaseState(database(more)).text;

it("says in one line how the database is doing", () => {
  expect(text({ state: "off" })).toBe("Off");
  expect(text({ state: "loading" })).toBe("Loading");
  expect(text({})).toBe("From 25 Dec 2026");
  expect(text({ source: "upload" })).toBe("Uploaded file, from 25 Dec 2026");
  expect(databaseState(database({ state: "outdated" }))).toEqual({ tone: "warn", text: "Not updated since 25 Dec 2026" });
  expect(text({ state: "failed", error: "unreachable", error_host: "github.com" })).toBe("Could not be loaded, github.com does not answer");
  expect(text({ state: "failed", error: "missing" })).toBe("Could not be loaded, there is no file with countries");
  expect(text({ state: "failed" })).toBe("Could not be loaded");
});

it("credits DB-IP only while its data is used", () => {
  expect(needsCredit(database({}))).toBe(false);
  expect(needsCredit(database({ source: "db-ip" }))).toBe(true);
  expect(needsCredit(database({ operator_source: "db-ip" }))).toBe(true);
});
