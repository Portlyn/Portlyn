import { expect, type Page } from "@playwright/test";

export const ADMIN_EMAIL = process.env.PORTLYN_TEST_ADMIN_EMAIL || "admin@example.test";

export const INITIAL_PASSWORD = process.env.PORTLYN_TEST_ADMIN_PASSWORD || "ChangeMeStrongerPasswordPlease!";

export const ADMIN_PASSWORD = process.env.PORTLYN_TEST_ADMIN_PASSWORD_AFTER_SETUP || "E2eSuitePassword!2026";

export const liveOnly = !process.env.PORTLYN_E2E_LIVE;
export const liveReason = "set PORTLYN_E2E_LIVE=1 to run against a live instance";

export async function fillLoginForm(page: Page, email: string, password: string) {
  await page.getByLabel("Email", { exact: true }).fill(email);
  await page.getByLabel("Password", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
}

export async function signIn(page: Page, email = ADMIN_EMAIL, password = ADMIN_PASSWORD) {
  await page.goto("/login");
  await fillLoginForm(page, email, password);
}

export async function signInExpectingSuccess(page: Page) {
  await signIn(page);
  await expect(page).toHaveURL(/\/overview/, { timeout: 15_000 });
  await skipSetup(page);
}

/** Codes are typed key by key, the form sends itself after the last one. */
export async function typeCode(page: Page, code: string) {
  await page.getByRole("textbox", { name: "Code", exact: true }).click();
  await page.keyboard.type(code);
}

export function mainNavigation(page: Page) {
  return page.getByRole("navigation", { name: "Main" });
}

export function setupHeading(page: Page) {
  return page.getByRole("heading", { name: /^(Set up your account|Add a second factor|Add your domain)$/ });
}

export async function skipSetup(page: Page) {
  const setup = setupHeading(page);
  await expect(setup.or(mainNavigation(page))).toBeVisible({ timeout: 15_000 });
  const skip = page.getByRole("button", { name: "Skip for now" });
  if (await skip.isVisible()) {
    await skip.click();
  }
  await expect(mainNavigation(page)).toBeVisible({ timeout: 15_000 });
}
