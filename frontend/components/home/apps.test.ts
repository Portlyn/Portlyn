import { describe, expect, it } from "vitest";

import { appURL, arrange, type MyApp, matching } from "@/components/home/apps";

const app = (id: number, extra: Partial<MyApp> = {}): MyApp => ({
  id,
  name: `App ${id}`,
  host: `a${id}.example.com`,
  path: "/",
  down: false,
  pinned: false,
  ...extra
});
const many = Array.from({ length: 10 }, (_, index) => app(index + 1));
const ids = (apps: MyApp[]) => apps.map((item) => item.id);

describe("start page", () => {
  it("shows a few apps all at the top", () => {
    const { top, rest } = arrange(many.slice(0, 8));
    expect(ids(top)).toHaveLength(8);
    expect(rest).toEqual([]);
  });

  it("puts the ones opened last at the top when there are many", () => {
    const apps = many.map((item) => (item.id === 7 ? { ...item, opened_at: "2026-12-31T10:00:00Z" } : item));
    const { top, rest } = arrange(apps);
    expect(ids(top)).toEqual([7, 1, 2, 3]);
    expect(rest.map((section) => [section.label, section.apps.length])).toEqual([["All apps", 6]]);
  });

  it("prefers what somebody pinned, and sorts the rest into sections", () => {
    const apps = [app(1, { pinned: true }), app(2, { section: "Media" }), app(3), app(4, { section: "Files" })];
    const { top, rest } = arrange(apps);
    expect(ids(top)).toEqual([1]);
    expect(rest.map((section) => section.label)).toEqual(["Files", "Media", "Other apps"]);
  });

  it("finds by name, address and section", () => {
    const apps = [app(1, { name: "Jellyfin", section: "Media" }), app(2, { name: "Paperless" })];
    expect(ids(matching(apps, "media jelly"))).toEqual([1]);
    expect(ids(matching(apps, "a2.example"))).toEqual([2]);
  });

  it("opens an app at its own address, on the port of the dashboard", () => {
    const { port } = window.location;
    expect(appURL(app(1, { path: "/photos" }))).toBe(`http://a1.example.com${port ? `:${port}` : ""}/photos`);
    expect(appURL(app(1))).not.toMatch(/\/$/);
  });
});
