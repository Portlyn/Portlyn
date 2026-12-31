import { readFileSync } from "node:fs";

import { expect, liveOnly, liveReason, test } from "./support/lab";

const FRANCE = "203.0.113.20";
const GERMANY = "198.51.100.20";

test.describe("limits", () => {
  test.skip(liveOnly, liveReason);

  test("a country is refused, named in the log and let in with one click", async ({ admin, lab, tools }) => {
    test.setTimeout(60_000);
    lab.onEnd(() => lab.api.delete("/settings/network/country-database/upload"));
    lab.onEnd(() => lab.api.patch("/settings/network", { country_database_enabled: false }));
    await admin.goto("/settings?area=network");
    await admin.locator('input[type="file"]').setInputFiles({ name: "countries.mmdb", mimeType: "application/octet-stream", buffer: readFileSync(tools.countries) });
    await expect(admin.getByRole("switch", { name: "Look up country and network operator" })).toBeChecked();
    expect((await lab.api.get(`/geo/lookup?ip=${FRANCE}`)).country).toBe("FR");

    const service = await lab.service("Radio", await lab.app("On air"), "public");
    await admin.goto(`/services/detail?id=${service.id}`);
    await admin.locator("section").filter({ has: admin.getByRole("heading", { name: "Access", exact: true }) }).getByRole("button", { name: "Edit" }).click();
    await admin.getByText("Limits and message", { exact: true }).click();
    await admin.getByRole("combobox", { name: "Allowed countries" }).click();
    await admin.keyboard.type("Germ");
    await admin.getByRole("option", { name: "Germany" }).click();
    await admin.keyboard.press("Escape");
    await admin.getByRole("button", { name: "Save", exact: true }).click();
    await expect(admin.getByRole("button", { name: "Save", exact: true })).toHaveCount(0);

    const german = await lab.visitor(undefined, { from: GERMANY });
    await german.goto(lab.address(service));
    await expect(german.getByRole("heading", { name: "On air" })).toBeVisible();
    const french = await lab.visitor(undefined, { from: FRANCE });
    await french.goto(lab.address(service));
    await expect(french.getByRole("heading", { name: "Radio is not available from here" })).toBeVisible();
    await expect(french.getByText(FRANCE)).toBeVisible();

    await admin.goto(`/access-log?service=${service.id}`);
    await admin.getByRole("button", { name: FRANCE }).first().click();
    await expect(admin.getByText("France is not in the allowed countries").last()).toBeVisible();
    await admin.getByRole("button", { name: "Allow France" }).click();
    await expect(admin.getByRole("button", { name: "Allow France" })).toHaveCount(0);
    await french.reload();
    await expect(french.getByRole("heading", { name: "On air" })).toBeVisible();
  });

  test("a named network decides who gets in and follows its changes", async ({ admin, lab }) => {
    const name = `Office ${lab.tag}`;
    await admin.goto("/networks");
    await admin.getByRole("button", { name: "New network" }).click();
    await admin.getByLabel("Name", { exact: true }).fill(name);
    await admin.getByRole("textbox", { name: "Addresses" }).fill("198.51.100.0/24");
    await admin.keyboard.press("Enter");
    await admin.getByRole("button", { name: "Create", exact: true }).click();
    await expect(admin.getByRole("row", { name })).toBeVisible();
    const network = (await lab.api.get<{ id: number; name: string }[]>("/networks")).find((item) => item.name === name)!;
    lab.onEnd(() => lab.api.delete(`/networks/${network.id}`));

    const service = await lab.service("Files", await lab.app("Shelf"), "public", { ip_allowlist: [`network:${name}`] });
    const from = (address: string) => lab.fetch(service, "/", { headers: { "X-Forwarded-For": address } });
    expect((await from(GERMANY)).status()).toBe(200);
    expect((await from(FRANCE)).status()).toBe(403);

    await admin.goto(`/access-log?service=${service.id}`);
    await admin.getByRole("button", { name: FRANCE }).first().click();
    await expect(admin.getByText("the address is not in the allowed networks").last()).toBeVisible();
    await lab.api.patch(`/networks/${network.id}`, { name, kind: "addresses", addresses: ["198.51.100.0/24", "203.0.113.0/24"] });
    await expect.poll(async () => (await from(FRANCE)).status()).toBe(200);
  });
});
