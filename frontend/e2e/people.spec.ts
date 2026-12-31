import { expect, test } from "@playwright/test";

import { liveOnly, liveReason, signInExpectingSuccess } from "./helpers";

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
    await expect(guest).toHaveURL(/\/services/, { timeout: 15_000 });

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
});
