import { readFileSync } from "node:fs";

import { expect, liveOnly, liveReason, test } from "./support/lab";
import { SSH_PASSWORD, SSH_USER } from "./support/tools";

test.describe("devices and terminal", () => {
  test.skip(liveOnly, liveReason);

  test("a person adds a phone and gets its config once", async ({ admin, lab }) => {
    lab.onEnd(() => lab.api.patch("/tunnel/settings", { enabled: false, devices_per_person: 0 }));
    await lab.api.patch("/tunnel/settings", { enabled: true, server_endpoint: `vpn.example.test:${lab.port + 12}`, listen_port: lab.port + 12 });
    await admin.goto("/settings?area=tunnel");
    await admin.getByRole("switch", { name: "People can add their own devices" }).click();
    await admin.locator("section, form").filter({ has: admin.getByRole("switch", { name: "People can add their own devices" }) }).getByRole("button", { name: "Save" }).last().click();
    await expect.poll(async () => (await lab.api.get("/tunnel/settings")).devices_per_person).toBeGreaterThan(0);

    const viewer = await lab.account();
    const page = await lab.visitor(viewer);
    await page.goto("/security");
    await page.getByRole("button", { name: "Add device" }).click();
    await page.getByRole("dialog").getByLabel("Name", { exact: true }).fill("Phone");
    await page.getByRole("dialog").getByRole("button", { name: "Add", exact: true }).click();
    const config = page.getByRole("dialog", { name: "WireGuard config for Phone" });
    await expect(config.getByRole("img", { name: "QR code for the WireGuard app" })).toBeVisible();
    const download = page.waitForEvent("download");
    await config.getByRole("button", { name: "Download" }).click();
    expect((await download).suggestedFilename()).toMatch(/\.conf$/);
    await config.getByRole("button", { name: "Done" }).click();
    await expect(page.getByRole("row", { name: "Phone" })).toContainText("Not connected");
    const text = readFileSync(await (await download).path(), "utf8");
    expect(text).toContain(`Endpoint = vpn.example.test:${lab.port + 12}`);
    expect(text).toMatch(/^PrivateKey = \S+$/m);

    const [device] = (await lab.api.get<{ id: number; name: string; user_id?: number }[]>("/clients")).filter((item) => item.user_id === viewer.id);
    expect(device?.name).toBe("Phone");
    await page.getByRole("button", { name: "Actions for Phone" }).click();
    await page.getByRole("menuitem", { name: "Remove" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Remove" }).click();
    await expect(page.getByRole("row", { name: "Phone" })).toHaveCount(0);
  });

  test("a terminal opens in the browser and ends when an admin says so", async ({ admin, lab, tools }) => {
    const service = await lab.service("Server", `ssh://127.0.0.1:${tools.sshPort}`);
    await admin.goto(lab.address(service));
    await admin.getByLabel("User name").fill(SSH_USER);
    await admin.getByLabel("Password", { exact: true }).fill("wrong");
    await admin.getByRole("button", { name: "Connect" }).click();
    await admin.getByRole("button", { name: "Trust and connect" }).click();
    await expect(admin.getByText("Wrong user name, password or key.")).toBeVisible();
    await admin.getByLabel("Password", { exact: true }).fill(SSH_PASSWORD);
    await admin.getByRole("button", { name: "Connect" }).click();
    const screen = admin.locator(".xterm-rows");
    await expect(screen).toContainText("Welcome to the test");
    await admin.keyboard.type("uptime please\n");
    await expect(screen).toContainText("UPTIME PLEASE");

    const viewer = await lab.account();
    const other = await lab.visitor(viewer);
    await other.goto(lab.address(service));
    await other.getByLabel("User name").fill(SSH_USER);
    await other.getByLabel("Password", { exact: true }).fill(SSH_PASSWORD);
    await other.getByRole("button", { name: "Connect" }).click();
    await expect(other.locator(".xterm-rows")).toContainText("Welcome to the test");

    const dashboard = await admin.context().newPage();
    await dashboard.goto(`/services/detail?id=${service.id}`);
    await dashboard.getByRole("button", { name: `End the session of ${viewer.email}` }).click();
    const confirm = dashboard.getByRole("alertdialog");
    if (await confirm.isVisible()) await confirm.getByRole("button", { name: /^End/ }).click();
    await expect(other.getByText("An admin ended this session.")).toBeVisible();
    await expect(screen).toContainText("UPTIME PLEASE");
    expect(await (await admin.request.get("/api/v1/audit-logs?limit=200")).text()).not.toContain(SSH_PASSWORD);
  });
});
