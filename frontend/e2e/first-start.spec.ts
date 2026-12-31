import { readFileSync } from "node:fs";

import { sections } from "../lib/navigation";
import { ADMIN_PASSWORD, mainNavigation, skipSetup } from "./helpers";
import { Api, expect, liveOnly, liveReason, test } from "./support/lab";
import { startFreshHub } from "./support/fresh-hub";
import { complaints, loading } from "./support/looks";

const OWNER = "owner@example.test";
const PASSPHRASE = "correct horse battery";

test.describe("a new hub", () => {
  test.skip(liveOnly, liveReason);

  test("is set up with the link from its log, and its empty pages open", async ({ page, baseURL }) => {
    const hub = await startFreshHub(baseURL!);
    try {
      await page.goto(hub.url);
      await expect(page.getByLabel("Setup code", { exact: true })).toBeVisible();
      await page.getByLabel("Setup code", { exact: true }).fill("WRONG-CODE");
      await page.getByRole("button", { name: "Continue" }).click();
      await expect(page.getByText("This code is not valid.")).toBeVisible();

      await page.goto(hub.setupLink);
      await expect(page.getByLabel("Address of the dashboard")).toHaveValue(new URL(hub.url).host);
      await page.getByLabel("Email", { exact: true }).fill(OWNER);
      await page.getByLabel("Password", { exact: true }).fill(ADMIN_PASSWORD);
      await page.getByRole("button", { name: "Create account" }).click();
      await expect(page).toHaveURL(new RegExp(`^${hub.url}/overview/?$`));
      await skipSetup(page);
      await expect(mainNavigation(page)).toBeVisible();

      const found = complaints(page);
      const settled = loading(page);
      for (const { href } of sections.flatMap((section) => section.pages)) {
        await page.goto(hub.url + href);
        await settled();
        await expect(page.getByRole("main")).toBeVisible();
      }
      expect(found).toEqual([]);

      await page.context().clearCookies();
      await page.goto(hub.setupLink);
      await expect(page).toHaveURL(new RegExp(`^${hub.url}/login/?$`));
      expect(hub.log()).not.toContain(ADMIN_PASSWORD);
    } finally {
      await hub.close();
    }
  });

  test("takes over a backup made in the dashboard", async ({ admin, lab, baseURL }) => {
    const app = await lab.app("Notes");
    const service = await lab.service("Notes", app, "public");
    await admin.goto("/system");
    await admin.locator("section").filter({ hasText: "Backup" }).getByRole("button", { name: "Download", exact: true }).first().click();
    await admin.getByLabel("Passphrase", { exact: true }).fill(PASSPHRASE);
    const started = admin.waitForEvent("download");
    await admin.getByRole("dialog").getByRole("button", { name: "Download" }).click();
    const file = await (await started).path();
    expect(readFileSync(file).includes(service.hostname)).toBe(false);

    const page = await lab.visitor();
    const hub = await startFreshHub(baseURL!);
    try {
      await page.goto(hub.setupLink);
      await page.getByRole("button", { name: "Restore a backup" }).click();
      await page.getByLabel("Backup", { exact: true }).last().setInputFiles(file);
      await page.getByLabel("Passphrase", { exact: true }).fill("not the passphrase");
      await page.getByRole("button", { name: "Restore", exact: true }).click();
      await expect(page.getByText("The passphrase is wrong")).toBeVisible();
      await page.getByLabel("Passphrase", { exact: true }).fill(PASSPHRASE);
      await page.getByRole("button", { name: "Restore", exact: true }).click();
      await expect(page).toHaveURL(new RegExp(`^${hub.url}/login/?$`), { timeout: 20_000 });

      const restored = await Api.signIn(hub.url);
      const services = await restored.get<{ hostname: string }[]>("/services");
      expect(services.map(({ hostname }) => hostname)).toContain(service.hostname);
      await restored.request.dispose();
      const answer = await page.request.get(`http://127.0.0.1:${new URL(hub.url).port}/`, { headers: { Host: service.hostname } });
      expect(await answer.text()).toContain("Notes");
    } finally {
      await hub.close();
    }
  });
});
