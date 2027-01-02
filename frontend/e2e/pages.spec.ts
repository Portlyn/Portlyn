import { areaHref, areas } from "../components/settings/areas";
import { sections } from "../lib/navigation";
import { expect, type Lab, liveOnly, liveReason, test } from "./support/lab";
import { complaints, loading, tooWide } from "./support/looks";

const SIZES = [
  { width: 1440, height: 900 },
  { width: 820, height: 1180 },
  { width: 360, height: 740 }
];
const LONG = "A rather long name that somebody gave to the photos of the whole family";

/** One of everything, with names that need room. */
async function fill(lab: Lab) {
  const app = await lab.app("Photos");
  const viewer = await lab.account("somebody.with.a.long.address");
  const group = await lab.group("Everybody who lives in the house", viewer);
  const service = await lab.service(LONG, app, { groups: [group], people: [viewer.id] }, { subdomain: "photos-of-the-whole-family-since-1987" });
  await lab.service("Cloud", "", "public", { targets: [{ url: app.url }, { url: "http://192.0.2.10:8080", mac: "02:00:5e:10:00:02" }] });
  await lab.api.post(`/services/${service.id}/links`, { name: LONG, max_uses: 3 });
  await lab.api.post(`/services/${service.id}/keys`, { name: LONG });
  const add = async (path: string, data: unknown) => {
    const item = await lab.api.post(path, data);
    const id = item.id ?? Object.values<{ id?: number } | null>(item).find((part) => part?.id)?.id;
    lab.onEnd(() => lab.api.delete(`${path}/${id}`));
    return item;
  };
  await add("/port-forwards", { name: LONG, protocol: "tcp", listen_port: lab.port + 13, target_host: "127.0.0.1", target_port: app.port, ip_allowlist: ["198.51.100.0/24"] });
  await add("/networks", { name: LONG, kind: "addresses", addresses: ["198.51.100.0/24", "2001:db8:1234:5678::/64"] });
  await add("/service-groups", { name: LONG, default_access_policy: { access_mode: "authenticated", allowed_roles: [], allowed_groups: [] } });
  await add("/invitations", { name: LONG, role: "viewer" });
  await add("/audit-webhooks", { name: LONG, url: "https://203.0.113.7/a/very/long/path/that/never/seems/to/end", active: false });
  await add("/api-tokens", { name: LONG, role: "viewer" });
  await lab.fetch(service, `/${"long/".repeat(20)}`);
  return { service: service.id, viewer: viewer.id, group };
}

test.describe("every page of the dashboard", () => {
  test.skip(liveOnly, liveReason);

  test("loads without errors and fits a desktop, a tablet and a phone", async ({ admin, lab }) => {
    test.setTimeout(120_000);
    const { service, viewer, group } = await fill(lab);
    const paths = [
      ...new Set([
        "/apps",
        "/security",
        ...sections.flatMap((section) => section.pages.map((page) => page.href)),
        ...areas.map(({ value }) => areaHref(value)),
        `/services/detail?id=${service}`,
        `/users/detail?id=${viewer}`,
        `/groups/detail?id=${group}`
      ])
    ];
    expect(paths.length).toBeGreaterThan(30);
    const found = complaints(admin);
    const settled = loading(admin);
    for (const path of paths) {
      await test.step(path, async () => {
        await admin.setViewportSize(SIZES[0]);
        await admin.goto(path);
        await expect(admin.getByRole("main")).toBeVisible();
        await settled();
        for (const size of SIZES) {
          await admin.setViewportSize(size);
          expect.soft(await tooWide(admin), `${path} at ${size.width}`).toEqual([]);
        }
      });
    }
    expect(found).toEqual([]);
  });
});
