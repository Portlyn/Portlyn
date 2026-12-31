import { expect, liveOnly, liveReason, test } from "./support/lab";

test.describe("states of a service", () => {
  test.skip(liveOnly, liveReason);

  test("a lockdown closes what is open to strangers, until it ends", async ({ admin, lab }) => {
    lab.onEnd(() => lab.api.put("/system/lockdown", { active: false }));
    const app = await lab.app("Shop");
    const open = await lab.service("Shop", app, "public");
    const kept = await lab.service("Status", app, "public", { stays_open: true });
    const viewer = await lab.account();
    const stranger = await lab.visitor();
    const member = await lab.visitor(viewer);

    await admin.goto("/overview");
    await admin.getByRole("button", { name: "Lockdown", exact: true }).click();
    const dialog = admin.getByRole("alertdialog", { name: "Let in only people with an account?" });
    await expect(dialog).toContainText("Shop");
    await expect(dialog).toContainText("Status");
    await dialog.getByRole("button", { name: "Start lockdown" }).click();
    await expect(admin.getByRole("button", { name: "End lockdown" })).toBeVisible();

    await stranger.goto(lab.address(open));
    await expect(stranger.getByLabel("Password", { exact: true })).toBeVisible();
    await stranger.goto(lab.address(kept));
    await expect(stranger.getByRole("heading", { name: "Shop" })).toBeVisible();
    await member.goto(lab.address(open));
    await expect(member.getByRole("heading", { name: "Shop" })).toBeVisible();

    await admin.getByRole("button", { name: "End lockdown" }).click();
    await admin.getByRole("alertdialog").getByRole("button", { name: "End lockdown" }).click();
    await expect(admin.getByRole("button", { name: "End lockdown" })).toHaveCount(0);
    await stranger.goto(lab.address(open));
    await expect(stranger.getByRole("heading", { name: "Shop" })).toBeVisible();
  });

  test("maintenance and pause show a page of their own", async ({ admin, lab }) => {
    const app = await lab.app("Blog");
    const service = await lab.service("Blog", app, "public");
    const visitor = await lab.visitor();
    await admin.goto(`/services/detail?id=${service.id}`);
    const menu = admin.getByRole("button", { name: "Actions for Blog" });

    await menu.click();
    await admin.getByRole("menuitem", { name: "Maintenance" }).click();
    await admin.getByRole("switch", { name: "Show the maintenance page now" }).click();
    await admin.getByLabel("Message", { exact: true }).fill("New shelves, back after lunch.");
    await admin.getByRole("button", { name: "Save", exact: true }).click();
    await expect(admin.getByRole("button", { name: "Save", exact: true })).toHaveCount(0);
    const answer = await visitor.goto(lab.address(service));
    expect(answer?.status()).toBe(503);
    await expect(visitor.getByRole("heading", { name: "Blog is under maintenance" })).toBeVisible();
    await expect(visitor.getByText("New shelves, back after lunch.")).toBeVisible();

    await lab.api.patch(`/services/${service.id}`, { delivery: { maintenance: { on: false } } });
    await visitor.reload();
    await expect(visitor.getByRole("heading", { name: "Blog", exact: true })).toBeVisible();

    await admin.reload();
    await menu.click();
    await admin.getByRole("menuitem", { name: "Pause" }).click();
    await expect.poll(async () => (await visitor.reload())?.status()).toBe(503);
    await expect(visitor.getByRole("heading", { name: "Blog is paused" })).toBeVisible();
    await menu.click();
    await admin.getByRole("menuitem", { name: "Resume" }).click();
    await expect.poll(async () => (await visitor.reload())?.status()).toBe(200);
  });

  test("a redirect keeps the rest of the address", async ({ admin, lab }) => {
    const app = await lab.app("New home");
    const goal = await lab.service("Home", app, "public");
    await admin.goto("/services");
    await admin.getByRole("button", { name: "New service" }).click();
    await admin.getByRole("button", { name: "Redirect", exact: true }).click();
    await admin.getByLabel("Name", { exact: true }).fill("Old home");
    await admin.getByLabel("Subdomain", { exact: true }).fill("old");
    await admin.getByRole("combobox", { name: "Domain" }).click();
    await admin.getByRole("option", { name: lab.domain }).click();
    await admin.getByLabel("Send visitors to").fill(lab.address(goal, ""));
    await admin.getByRole("button", { name: "Create", exact: true }).click();
    await expect(admin.getByRole("heading", { name: "Old home" })).toBeVisible();
    const id = new URL(admin.url()).searchParams.get("id");
    lab.onEnd(() => lab.api.delete(`/services/${id}`));

    const visitor = await lab.visitor();
    await visitor.goto(lab.address({ hostname: `old.${lab.domain}` }, "/photos?year=2026"));
    await expect(visitor.getByText("GET /photos?year=2026")).toBeVisible();
    expect(new URL(visitor.url()).hostname).toBe(goal.hostname);
  });

  test("the second target takes over when the first is gone", async ({ lab }) => {
    const first = await lab.app("First machine");
    const second = await lab.app("Second machine");
    const service = await lab.service("Cloud", "", "public", { targets: [{ url: first.url }, { url: second.url }] });
    const visitor = await lab.visitor();
    await visitor.goto(lab.address(service));
    await expect(visitor.getByRole("heading", { name: "First machine" })).toBeVisible();
    await first.stop();
    await visitor.reload();
    await expect(visitor.getByRole("heading", { name: "Second machine" })).toBeVisible();
  });

  test("a sleeping machine is woken and its page opens by itself", async ({ lab }) => {
    const app = await lab.app("Awake");
    await app.stop();
    const service = await lab.service("Attic", "", "public", { targets: [{ url: app.url, mac: "02:00:5e:10:00:01" }] });
    const visitor = await lab.visitor();
    await visitor.goto(lab.address(service, "/films"));
    await expect(visitor.getByRole("heading", { name: "Waking up Attic" })).toBeVisible();
    await app.start();
    await expect(visitor.getByText("GET /films")).toBeVisible({ timeout: 20_000 });
  });
});
