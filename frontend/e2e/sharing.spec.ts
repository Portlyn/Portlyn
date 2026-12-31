import { expect, liveOnly, liveReason, test } from "./support/lab";

test.describe("sharing", () => {
  test.skip(liveOnly, liveReason);

  test("a link lets in as many people as it is made for, until it is ended", async ({ admin, lab }) => {
    const service = await lab.service("Party", await lab.app("Guest list"));
    await admin.goto(`/services/detail?id=${service.id}`);
    await admin.getByRole("button", { name: "Share", exact: true }).click();
    const dialog = admin.getByRole("dialog", { name: "Share Party" });
    await dialog.getByLabel("Name", { exact: true }).fill("Birthday");
    await dialog.getByRole("combobox", { name: "For" }).click();
    await admin.getByRole("option", { name: "Several people" }).click();
    await dialog.getByLabel("Number of people").fill("2");
    await dialog.getByRole("button", { name: "Create link" }).click();
    const link = await dialog.locator("code").innerText();
    await dialog.getByRole("button", { name: "Done" }).click();

    const guests = [await lab.visitor(), await lab.visitor()];
    for (const guest of guests) {
      await guest.goto(link);
      await guest.getByRole("button", { name: "Open", exact: true }).click();
      await expect(guest.getByRole("heading", { name: "Guest list" })).toBeVisible();
      expect(guest.url()).not.toContain(new URL(link).search || "never");
    }
    const third = await lab.visitor();
    await third.goto(link);
    await expect(third.getByRole("heading", { name: "This link no longer works" })).toBeVisible();

    await admin.reload();
    await expect(admin.getByRole("row", { name: "Birthday" }).first()).toContainText("2 of 2");
    await admin.getByRole("button", { name: "End Birthday now" }).click();
    await admin.getByRole("button", { name: "End now", exact: true }).last().click();
    await expect(admin.getByRole("button", { name: "End Birthday now" })).toHaveCount(0);
    for (const guest of guests) {
      await guest.reload();
      await expect(guest.getByLabel("Password", { exact: true })).toBeVisible();
    }
  });

  test("a key lets an app read, but not change", async ({ admin, lab }) => {
    const app = await lab.app("Feed");
    const service = await lab.service("Feed", app);
    await admin.goto(`/services/detail?id=${service.id}`);
    await admin.getByRole("button", { name: "New key" }).click();
    await admin.getByLabel("Name", { exact: true }).fill("Phone");
    await admin.getByRole("radio", { name: "Only read" }).click();
    await admin.getByRole("button", { name: "Create", exact: true }).click();
    const created = admin.getByRole("dialog", { name: "Key for Phone" });
    const [key, header] = await created.locator("code").allInnerTexts();
    await created.getByRole("button", { name: "Done" }).click();
    const [name, value] = header.split(/:\s*/);
    expect(value).toContain(key);

    expect((await lab.fetch(service, "/list")).status()).toBe(401);
    expect((await lab.fetch(service, "/list", { headers: { [name]: "wrong" } })).status()).toBe(401);
    const read = await lab.fetch(service, "/list", { headers: { [name]: value } });
    expect(read.status()).toBe(200);
    expect(JSON.stringify(app.seen)).not.toContain(key);
    expect((await lab.fetch(service, "/list", { method: "DELETE", headers: { [name]: value } })).ok()).toBe(false);
    expect(app.seen.map(({ method }) => method)).toEqual(["GET"]);

    await admin.reload();
    await admin.getByRole("button", { name: "Actions for Phone" }).click();
    await admin.getByRole("menuitem", { name: "Revoke" }).click();
    await admin.getByRole("button", { name: "Revoke", exact: true }).click();
    await expect(admin.getByRole("row", { name: "Phone" })).toHaveCount(0);
    expect((await lab.fetch(service, "/list", { headers: { [name]: value } })).status()).toBe(401);
  });

  test("the mobile app of a known service gets in, its website asks to sign in", async ({ admin, lab }) => {
    const app = await lab.app("Library");
    await lab.domainRecord();
    await admin.goto("/services");
    await admin.getByRole("button", { name: "New service" }).click();
    await admin.getByRole("combobox", { name: "App", exact: true }).click();
    await admin.getByRole("option", { name: "Immich" }).click();
    await admin.getByRole("combobox", { name: "Domain" }).click();
    await admin.getByRole("option", { name: lab.domain }).click();
    await admin.getByLabel("Subdomain", { exact: true }).fill("media");
    await admin.getByLabel("Host", { exact: true }).fill("127.0.0.1");
    await admin.getByLabel("Port", { exact: true }).fill(String(app.port));
    await admin.getByRole("switch", { name: "Let the mobile app in" }).click();
    await admin.getByRole("button", { name: "Create", exact: true }).click();
    await expect(admin.getByRole("heading", { name: "Immich" })).toBeVisible();
    const id = new URL(admin.url()).searchParams.get("id");
    lab.onEnd(() => lab.api.delete(`/services/${id}`));

    const service = { hostname: `media.${lab.domain}` };
    expect((await lab.fetch(service, "/")).status()).toBe(401);
    expect((await lab.fetch(service, "/api/server/ping")).status()).toBe(200);
    expect((await lab.fetch(service, "/api/../admin")).status()).toBe(401);
  });
});
