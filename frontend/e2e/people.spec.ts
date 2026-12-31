import { liveOnly, liveReason, signInExpectingSuccess } from "./helpers";
import { expect, test } from "./support/lab";

test.describe("people", () => {
  test.skip(liveOnly, liveReason);

  test("somebody comes in with an invitation, once", async ({ page, browser }) => {
    const name = `E2E ${Date.now()}`;
    await signInExpectingSuccess(page);
    await page.goto("/users");
    await page.getByRole("button", { name: "Invite", exact: true }).click();
    const drawer = page.getByRole("dialog", { name: "Invite somebody" });
    await drawer.getByLabel("Name", { exact: true }).fill(name);
    await drawer.getByRole("button", { name: "Invite", exact: true }).click();
    const link = await page.getByRole("dialog", { name: `Invitation for ${name}` }).locator("code").innerText();
    await page.getByRole("button", { name: "Done" }).click();
    await expect(page.getByRole("row", { name })).toBeVisible();

    const guest = await (await browser.newContext()).newPage();
    await guest.goto(link);
    await expect(guest.getByRole("heading", { name: `Welcome, ${name}` })).toBeVisible({ timeout: 15_000 });
    await guest.getByLabel("Email").fill(`e2e-${Date.now()}@example.test`);
    await guest.getByLabel("Password", { exact: true }).fill("E2eGuestPassword!2026");
    await guest.getByRole("button", { name: "Create account" }).click();
    await expect(guest).toHaveURL(/\/apps/, { timeout: 15_000 });

    await guest.context().clearCookies();
    await guest.goto("/login");
    await guest.goto(link);
    await expect(guest.getByRole("heading", { name: "This invitation does not work" })).toBeVisible({ timeout: 15_000 });
    await guest.context().close();

    await page.reload();
    await page.getByRole("button", { name: `Actions for ${name}` }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await page.getByRole("button", { name: "Delete", exact: true }).click();
    await expect(page.getByRole("row", { name })).toHaveCount(0, { timeout: 15_000 });
  });

  test("an invitation by email brings a group along, until the account is turned off", async ({ admin, lab, mail }) => {
    const group = await lab.group("Choir");
    const service = await lab.service("Scores", await lab.app("Sheets"), { groups: [group] });
    const email = `noah-${lab.tag}@example.test`;
    lab.onEnd(async () => {
      for (const user of await lab.api.get("/users")) if (user.email === email) await lab.api.delete(`/users/${user.id}`);
    });
    await admin.goto("/users");
    await admin.getByRole("button", { name: "Invite", exact: true }).click();
    const drawer = admin.getByRole("dialog", { name: "Invite somebody" });
    await drawer.getByLabel("Email", { exact: true }).fill(email);
    await drawer.getByRole("combobox", { name: "Groups" }).click();
    await admin.getByRole("option", { name: `Choir ${lab.tag}` }).click();
    await admin.keyboard.press("Escape");
    await drawer.getByRole("button", { name: "Invite", exact: true }).click();
    await expect(admin.getByRole("dialog", { name: `Invitation for ${email}` })).toBeVisible();
    await expect.poll(() => mail.to(email).length).toBe(1);
    const link = /https?:\/\/\S+/.exec(mail.to(email)[0].text)?.[0];

    const guest = await lab.visitor();
    await guest.goto(link!);
    await guest.getByLabel("Your name").fill("Noah");
    await guest.getByLabel("Password", { exact: true }).fill("E2eGuestPassword!2026");
    await guest.getByRole("button", { name: "Create account" }).click();
    await expect(guest.getByRole("link", { name: "Scores" })).toBeVisible();
    await guest.goto(lab.address(service));
    await expect(guest.getByRole("heading", { name: "Sheets" })).toBeVisible();

    const { id } = (await lab.api.get<{ id: number; email: string }[]>("/users")).find((user) => user.email === email)!;
    await lab.api.patch(`/users/${id}`, { active: false });
    await guest.reload();
    await expect(guest.getByLabel("Password", { exact: true })).toBeVisible();
  });
});
