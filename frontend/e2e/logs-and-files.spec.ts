import { readFileSync } from "node:fs";

import { expect, liveOnly, liveReason, test } from "./support/lab";

test.describe("log, files and alerts", () => {
  test.skip(liveOnly, liveReason);

  test("the request log finds what somebody looks for", async ({ admin, lab }) => {
    const service = await lab.service("Garden", await lab.app("Garden"), "public");
    const other = await lab.service("Cellar", await lab.app("Cellar"));
    await lab.fetch(service, "/roses");
    await lab.fetch(service, "/tulips", { method: "POST", data: "x" });
    await lab.fetch(other, "/wine");
    await admin.goto("/access-log");
    const rows = admin.getByRole("button", { name: new RegExp(`(GET|POST) (garden|cellar)\\.${lab.tag}\\.`) });
    await expect(rows.filter({ hasText: "/wine" })).toBeVisible();

    await admin.getByRole("searchbox", { name: "Search requests" }).fill(`roses ${lab.tag}`);
    await expect(rows).toHaveCount(1);
    await expect(rows).toContainText("/roses");
    await admin.getByRole("searchbox", { name: "Search requests" }).fill("");

    await admin.getByRole("button", { name: "Filters" }).click();
    await admin.getByRole("combobox", { name: "Service" }).click();
    await admin.getByRole("option", { name: "Garden" }).click();
    await admin.getByRole("combobox", { name: "Method" }).click();
    await admin.getByRole("option", { name: "POST" }).click();
    await admin.getByRole("button", { name: "Done" }).click();
    await expect(rows).toHaveCount(1);
    await expect(rows).toContainText("/tulips");
    const started = admin.waitForEvent("download");
    await admin.getByRole("button", { name: "Export" }).click();
    const file = readFileSync(await (await started).path(), "utf8");
    expect(file).toContain("/tulips");
    expect(file).not.toContain("/roses");

    await lab.fetch(service, "/daisies", { method: "POST", data: "x" });
    await expect(rows.filter({ hasText: "/daisies" })).toBeVisible();
  });

  test("the setup goes out as a file, and a changed file is shown before it counts", async ({ admin, lab }) => {
    const service = await lab.service("Library", await lab.app("Books"));
    await admin.goto("/system");
    const panel = admin.locator("section").filter({ has: admin.getByRole("heading", { name: "Setup as a file" }) }).last();
    const started = admin.waitForEvent("download");
    await panel.getByRole("button", { name: "Download" }).click();
    const text = readFileSync(await (await started).path(), "utf8");
    expect(text).toContain("Library");

    const choose = (content: string) =>
      admin.getByLabel("Setup file").setInputFiles({ name: "portlyn.yaml", mimeType: "application/yaml", buffer: Buffer.from(content) });
    const drawer = admin.getByRole("dialog", { name: "portlyn.yaml" });
    await choose(text);
    await expect(drawer).toContainText("Nothing to change.");
    await drawer.getByRole("button", { name: "Close" }).last().click();

    await choose(text.replaceAll("Library", "Reading room"));
    await expect(drawer).toContainText("Reading room");
    const name = async () => (await lab.api.get(`/services/${service.id}`)).name;
    expect(await name()).toBe("Library");
    await drawer.getByRole("button", { name: "Cancel" }).click();
    expect(await name()).toBe("Library");

    await choose("services: [");
    await expect(drawer.getByRole("alert")).toBeVisible();
  });

  test("a test message reaches everybody who gets alerts", async ({ admin, lab, mail }) => {
    const address = `alerts-${lab.tag}@example.test`;
    lab.onEnd(() => lab.api.patch("/settings/alerts", { emails: [] }));
    await admin.goto("/audit-webhooks");
    await admin.getByRole("textbox", { name: "Send outages to" }).fill(address);
    await admin.keyboard.press("Enter");
    await admin.getByRole("button", { name: "Save", exact: true }).click();
    await admin.getByRole("button", { name: "Send test" }).click();
    await expect(admin.getByText("Sent.")).toBeVisible();
    expect(mail.to(address)).toHaveLength(1);
  });
});
