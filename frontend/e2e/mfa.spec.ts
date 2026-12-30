import { expect, test, type Page } from "@playwright/test";

import { ADMIN_EMAIL, ADMIN_PASSWORD, liveOnly, liveReason, signIn, signInExpectingSuccess, typeCode } from "./helpers";
import { unusedTotp } from "./totp";

test.describe.configure({ mode: "serial" });

const setupButton = (page: Page) => page.getByRole("button", { name: "Set up authenticator" });
const turnOffButton = (page: Page) => page.getByRole("button", { name: "Turn off", exact: true });

async function startSetupAndReadSecret(page: Page): Promise<string> {
  await setupButton(page).click();
  const secret = page.locator("code").filter({ hasText: /^[A-Z2-7]{16,}$/ });
  await expect(secret).toBeVisible({ timeout: 15_000 });
  return (await secret.innerText()).trim();
}

async function disableMfa(page: Page, secret: string, used: Set<string>) {
  await page.goto("/security");
  await expect(turnOffButton(page).or(setupButton(page))).toBeVisible({ timeout: 10_000 });
  if (!(await turnOffButton(page).isVisible())) {
    return;
  }
  await turnOffButton(page).click();
  const dialog = page.getByRole("alertdialog");
  await dialog.getByLabel("Current code").fill(await unusedTotp(secret, used));
  await dialog.getByRole("button", { name: "Turn off", exact: true }).click();
  await expect(setupButton(page)).toBeVisible({ timeout: 15_000 });
}

test.describe("totp second factor", () => {
  test.skip(liveOnly, liveReason);
  test.setTimeout(120_000);

  test("can be enabled, used to log in, and turned off again", async ({ page }) => {
    const used = new Set<string>();

    await signInExpectingSuccess(page);
    await page.goto("/security");
    await expect(page.getByRole("heading", { name: "Authenticator app" })).toBeVisible();

    const secret = await startSetupAndReadSecret(page);
    expect(secret).toMatch(/^[A-Z2-7]+$/);

    try {
      await typeCode(page, await unusedTotp(secret, used));
      await expect(page.getByText(/save these now/i)).toBeVisible({ timeout: 15_000 });
      await expect(page.getByRole("list", { name: "Recovery codes" }).getByRole("listitem")).not.toHaveCount(0);
      await page.getByRole("button", { name: "Done", exact: true }).click();
      await expect(turnOffButton(page)).toBeVisible();

      await page.context().clearCookies();
      await signIn(page, ADMIN_EMAIL, ADMIN_PASSWORD);
      await expect(page.getByRole("heading", { name: "Enter your code" })).toBeVisible({ timeout: 15_000 });
      await expect(page).toHaveURL(/\/login/);

      await typeCode(page, await unusedTotp(secret, used));
      await expect(page).toHaveURL(/\/overview/, { timeout: 15_000 });
    } finally {
      await disableMfa(page, secret, used).catch((err) => console.warn("mfa cleanup failed:", err));
    }
  });

  test("does not enable mfa for a wrong code", async ({ page }) => {
    const used = new Set<string>();

    await signInExpectingSuccess(page);
    await page.goto("/security");

    const secret = await startSetupAndReadSecret(page);

    try {
      await typeCode(page, "000000");
      await expect(page.getByText("This code is not valid.")).toBeVisible({ timeout: 15_000 });
      await page.reload();
      await expect(page).toHaveURL(/\/security/);
      await expect(setupButton(page)).toBeVisible({ timeout: 15_000 });
      await expect(turnOffButton(page)).toHaveCount(0);
    } finally {
      await disableMfa(page, secret, used).catch(() => undefined);
    }
  });
});
