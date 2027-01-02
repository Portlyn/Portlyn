import { chromium, expect, type FullConfig } from "@playwright/test";

import { ADMIN_EMAIL, ADMIN_PASSWORD, fillLoginForm, INITIAL_PASSWORD, setupHeading, skipSetup } from "./helpers";

async function globalSetup(config: FullConfig) {
  if (!process.env.PORTLYN_E2E_LIVE) {
    return;
  }

  const baseURL = config.projects[0]?.use?.baseURL || process.env.PLAYWRIGHT_BASE_URL || "http://localhost:3000";
  const browser = await chromium.launch();
  const page = await browser.newPage({ baseURL, ignoreHTTPSErrors: true });

  try {
    await page.goto("/login");
    await fillLoginForm(page, ADMIN_EMAIL, ADMIN_PASSWORD);
    const alreadySetUp = await page
      .waitForURL(/\/overview/, { timeout: 8_000 })
      .then(() => true)
      .catch(() => false);

    if (alreadySetUp) {
      await skipSetup(page);
      return;
    }

    await page.goto("/login");
    await fillLoginForm(page, ADMIN_EMAIL, INITIAL_PASSWORD);
    await page.waitForURL(/\/overview/, { timeout: 15_000 });

    await expect(setupHeading(page)).toBeVisible({ timeout: 15_000 });

    const newPassword = page.getByLabel("New password", { exact: true });
    if (await newPassword.isVisible()) {
      await newPassword.fill(ADMIN_PASSWORD);
      await page.getByLabel("Repeat new password").fill(ADMIN_PASSWORD);
      await page.getByRole("button", { name: "Continue", exact: true }).click();
      await expect(newPassword).toBeHidden({ timeout: 15_000 });
    }

    await skipSetup(page);
  } finally {
    await browser.close();
  }
}

export default globalSetup;
