import { expect, test } from "@playwright/test";

import { ADMIN_EMAIL, ADMIN_PASSWORD, fillLoginForm, liveOnly, liveReason, mainNavigation, signIn, signInExpectingSuccess } from "./helpers";

test.describe("login page", () => {
  test("renders the password form", async ({ page }) => {
    await page.goto("/login");
    await expect(page.getByLabel("Email", { exact: true })).toBeVisible();
    await expect(page.getByLabel("Password", { exact: true })).toBeVisible();
    await expect(page.getByRole("button", { name: "Sign in", exact: true })).toBeVisible();
  });

  test("stays on /login when the form is empty", async ({ page }) => {
    await page.goto("/login");
    await page.getByRole("button", { name: "Sign in", exact: true }).click();
    await expect(page.getByText("Enter your email")).toBeVisible();
    await expect(page.getByText("Enter your password")).toBeVisible();
    await expect(page).toHaveURL(/\/login/);
  });

  test("offers passkey sign in", async ({ page }) => {
    await page.goto("/login");
    await expect(page.getByRole("button", { name: "Use a passkey" })).toBeVisible();
  });
});

test.describe("authentication", () => {
  test.skip(liveOnly, liveReason);

  test("admin can sign in and lands on the overview", async ({ page }) => {
    await signInExpectingSuccess(page);
    await expect(mainNavigation(page)).toBeVisible();
    await page.goto("/services");
    await expect(page.getByRole("heading", { name: "Services" })).toBeVisible();
  });

  test("rejects a wrong password without leaving the login page", async ({ page }) => {
    await signIn(page, ADMIN_EMAIL, "definitely-not-the-password");
    await expect(page.getByText("Wrong email or password.")).toBeVisible();
    await expect(page).toHaveURL(/\/login/);
    await expect(mainNavigation(page)).toHaveCount(0);
  });

  test("rejects an unknown account", async ({ page }) => {
    await signIn(page, "nobody@example.test", "definitely-not-the-password");
    await expect(page.getByText("Wrong email or password.")).toBeVisible();
    await expect(page).toHaveURL(/\/login/);
  });

  test("goes to the requested page after a failed attempt", async ({ page }) => {
    await page.goto("/login?next=/services");
    await fillLoginForm(page, ADMIN_EMAIL, "definitely-not-the-password");
    await expect(page.getByText("Wrong email or password.")).toBeVisible();
    await fillLoginForm(page, ADMIN_EMAIL, ADMIN_PASSWORD);
    await expect.poll(() => new URL(page.url()).pathname, { timeout: 15_000 }).toMatch(/^\/services/);
  });

  test("ignores a next address on another host", async ({ page }) => {
    await page.goto("/login?next=//example.com/services");
    await fillLoginForm(page, ADMIN_EMAIL, ADMIN_PASSWORD);
    await expect(page).toHaveURL(/^[^?]*\/overview/, { timeout: 15_000 });
  });

  test("keeps the session across a reload", async ({ page }) => {
    await signInExpectingSuccess(page);
    await page.reload();
    await expect(page).toHaveURL(/\/overview/);
    await expect(mainNavigation(page)).toBeVisible();
  });

  test("stays signed in when the access token runs out", async ({ page, context }) => {
    await signInExpectingSuccess(page);
    await context.clearCookies({ name: /^portlyn_(session|csrf)$/ });
    await page.goto("/services");
    await expect(page.getByRole("heading", { name: "Services" })).toBeVisible();
    await expect(page).toHaveURL(/\/services/);
  });

  test("asks to sign in again after the session was ended elsewhere", async ({ page, context }) => {
    await signInExpectingSuccess(page);
    const cookies = await context.cookies();
    const csrf = cookies.find((cookie) => cookie.name === "portlyn_csrf")?.value ?? "";
    await context.request.post("/api/v1/sessions/revoke-all", { headers: { "X-CSRF-Token": csrf } });
    await context.addCookies(cookies);
    await page.goto("/services");
    await expect(page).toHaveURL(/\/login\/?\?next=%2Fservices/, { timeout: 15_000 });
  });

  test("sends an unauthenticated visitor to the login page", async ({ page }) => {
    await page.goto("/services");
    await expect(page).toHaveURL(/\/login/, { timeout: 15_000 });
  });
});
