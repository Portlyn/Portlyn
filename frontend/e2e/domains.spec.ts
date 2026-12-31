import { expect, test, type Page } from "@playwright/test";

import { liveOnly, liveReason, signInExpectingSuccess } from "./helpers";

test.describe.configure({ mode: "serial" });

const DOMAIN = "e2e-suite.example.test";

async function createDomainIfMissing(page: Page) {
  await page.goto("/domains");
  const newDomain = page.getByRole("button", { name: "New domain" });
  await expect(newDomain).toBeEnabled({ timeout: 15_000 });
  if (await page.getByText(DOMAIN).isVisible().catch(() => false)) {
    return;
  }
  await newDomain.click();
  await page.getByLabel("Domain", { exact: true }).fill(DOMAIN);
  await page.getByRole("button", { name: "Create", exact: true }).click();
  await expect(page.getByRole("button", { name: "Edit", exact: true })).toBeVisible({ timeout: 15_000 });
  await page.keyboard.press("Escape");
}

test.describe("domains and routing", () => {
  test.skip(liveOnly, liveReason);
  test.setTimeout(15_000);

  test("creates a domain and keeps it after a reload", async ({ page }) => {
    await signInExpectingSuccess(page);
    await createDomainIfMissing(page);

    await page.reload();
    await expect(page.getByText(DOMAIN)).toBeVisible({ timeout: 15_000 });
  });

  test("persists an ip allowlist change", async ({ page }) => {
    await signInExpectingSuccess(page);
    await createDomainIfMissing(page);

    await page.getByRole("button", { name: DOMAIN, exact: true }).click();
    await page.getByRole("button", { name: "Edit", exact: true }).click();
    await page.getByText("More", { exact: true }).last().click();
    await page.getByLabel("Allowed networks").fill("203.0.113.0/24");
    await page.keyboard.press("Enter");
    await page.keyboard.press("Tab");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByRole("button", { name: "Save", exact: true })).toHaveCount(0, { timeout: 15_000 });

    await page.reload();
    await page.getByRole("button", { name: DOMAIN, exact: true }).click();
    await expect(page.getByRole("definition").filter({ hasText: "203.0.113.0/24" })).toBeVisible();
  });

  test("publishes a service, limits it to admins and deletes it", async ({ page }) => {
    await signInExpectingSuccess(page);
    await createDomainIfMissing(page);

    await page.goto("/services");
    await page.getByRole("button", { name: "New service" }).click();
    await page.getByLabel("Name", { exact: true }).fill("E2E notes");
    await page.getByLabel("Subdomain", { exact: true }).fill("notes");
    await page.getByRole("combobox", { name: "Domain" }).click();
    await page.getByRole("option", { name: DOMAIN }).click();
    await page.getByLabel("Host", { exact: true }).fill("127.0.0.1");
    await page.getByLabel("Port", { exact: true }).fill("9");
    await page.getByRole("button", { name: "Create", exact: true }).click();

    await expect(page.getByRole("heading", { name: "E2E notes" })).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText(`notes.${DOMAIN}`)).toBeVisible();
    await expect(page.getByText("Everyone with an account")).toBeVisible();

    await page.getByRole("button", { name: "Edit", exact: true }).first().click();
    await page.getByRole("radio", { name: "Only some people or groups" }).click();
    await page.getByRole("combobox", { name: "People and groups" }).click();
    await page.getByRole("option", { name: "Admins" }).click();
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByRole("button", { name: "Save", exact: true })).toHaveCount(0, { timeout: 15_000 });
    await page.reload();
    await expect(page.getByRole("definition").filter({ hasText: /^Admins$/ })).toBeVisible({ timeout: 15_000 });

    await page.getByRole("button", { name: "Actions for E2E notes" }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await page.getByRole("button", { name: "Delete", exact: true }).click();
    await expect(page.getByText("No services yet.")).toBeVisible({ timeout: 15_000 });
  });

  test("deletes the domain again", async ({ page }) => {
    await signInExpectingSuccess(page);
    await createDomainIfMissing(page);

    await page.getByRole("button", { name: `Actions for ${DOMAIN}` }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await page.getByRole("button", { name: "Delete", exact: true }).click();
    await expect(page.getByText(DOMAIN)).toHaveCount(0, { timeout: 15_000 });
  });
});
