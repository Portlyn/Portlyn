import { expect, test, type Page } from "@playwright/test";

import { ADMIN_EMAIL, liveOnly, liveReason, signInExpectingSuccess } from "./helpers";

test.describe.configure({ mode: "serial" });

async function addVirtualAuthenticator(page: Page) {
  const client = await page.context().newCDPSession(page);
  await client.send("WebAuthn.enable");
  const { authenticatorId } = await client.send("WebAuthn.addVirtualAuthenticator", {
    options: {
      protocol: "ctap2",
      transport: "internal",
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true
    }
  });
  return { client, authenticatorId };
}

test.describe("passkeys", () => {
  test.skip(liveOnly, liveReason);
  test.setTimeout(90_000);

  test("shows the passkey section on the security page", async ({ page }) => {
    await signInExpectingSuccess(page);
    await page.goto("/security");
    await expect(page.getByRole("heading", { name: "Passkeys" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Add passkey" })).toBeVisible();
  });

  test("registers a passkey and uses it to sign in", async ({ page }) => {
    const { client, authenticatorId } = await addVirtualAuthenticator(page);

    try {
      await signInExpectingSuccess(page);
      await page.goto("/security");

      await page.getByRole("button", { name: "Add passkey" }).click();
      await page.getByLabel("Name").fill("e2e-virtual-key");
      await page.getByRole("button", { name: "Add", exact: true }).click();
      await expect(page.getByRole("row", { name: /e2e-virtual-key/ })).toBeVisible({ timeout: 20_000 });

      await page.context().clearCookies();
      await page.goto("/login");
      await page.getByLabel("Email", { exact: true }).fill(ADMIN_EMAIL);
      await page.getByRole("button", { name: "Use a passkey" }).click();
      await expect(page).toHaveURL(/\/overview/, { timeout: 20_000 });

      await page.goto("/security");
      await page.getByRole("button", { name: "Actions for e2e-virtual-key" }).click();
      await page.getByRole("menuitem", { name: "Remove" }).click();
      await page.getByRole("alertdialog").getByRole("button", { name: "Remove" }).click();
      await expect(page.getByRole("row", { name: /e2e-virtual-key/ })).toHaveCount(0, { timeout: 15_000 });
    } finally {
      await client.send("WebAuthn.removeVirtualAuthenticator", { authenticatorId }).catch(() => undefined);
    }
  });
});
