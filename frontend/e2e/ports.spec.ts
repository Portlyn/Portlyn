import { expect, test } from "@playwright/test";

import { liveOnly, liveReason, signInExpectingSuccess } from "./helpers";

const NAME = "e2e-game";
const PORT = "42456-42457";

test.describe("ports", () => {
  test.skip(liveOnly, liveReason);
  test.setTimeout(90_000);

  test("creates, edits, disables and deletes a port", async ({ page }) => {
    await signInExpectingSuccess(page);
    await page.goto("/ports");

    await page.getByRole("button", { name: "New port" }).click();
    await page.getByLabel("Name", { exact: true }).fill(NAME);
    await page.getByLabel("Public port").fill("nope");
    await page.getByLabel("Target host").fill("127.0.0.1");
    await page.getByRole("button", { name: "Create", exact: true }).click();
    await expect(page.getByText("A port or a range of up to")).toBeVisible();

    await page.getByRole("button", { name: "UDP", exact: true }).click();
    await page.getByLabel("Public port").fill(PORT);
    await page.getByRole("button", { name: "Create", exact: true }).click();
    const row = page.getByRole("row", { name: NAME });
    await expect(row.getByText(`${PORT} UDP`)).toBeVisible({ timeout: 15_000 });
    await expect(row.getByText("Open", { exact: true })).toBeVisible();

    await row.getByRole("button", { name: NAME, exact: true }).click();
    await page.getByLabel("Target port").fill("5000");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(row.getByText("127.0.0.1:5000-5001")).toBeVisible({ timeout: 15_000 });

    const menu = page.getByRole("button", { name: `Actions for ${NAME}` });
    await menu.click();
    await page.getByRole("menuitem", { name: "Pause" }).click();
    await expect(row.getByText("Paused")).toBeVisible({ timeout: 15_000 });

    await menu.click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await page.getByRole("button", { name: "Delete", exact: true }).click();
    await expect(page.getByRole("row", { name: NAME })).toHaveCount(0, { timeout: 15_000 });
  });
});
