import type { Page } from "@playwright/test";

import { ADMIN_EMAIL, ADMIN_PASSWORD, fillLoginForm, mainNavigation } from "./helpers";
import { expect, liveOnly, liveReason, test } from "./support/lab";
import { tooWide } from "./support/looks";

const PHONE = { viewport: { width: 360, height: 740 }, isMobile: true, hasTouch: true, deviceScaleFactor: 2 };

const fits = async (page: Page) => expect(await tooWide(page)).toEqual([]);

test.describe("on a phone", () => {
  test.skip(liveOnly, liveReason);

  test("somebody signs in for a service, asks for another and opens the start page", async ({ lab }) => {
    const app = await lab.app("Pictures");
    const viewer = await lab.account();
    const open = await lab.service("Pictures of everybody in the family", app);
    const closed = await lab.service("Paperwork that is nobody else's business", app, { roles: ["admin"] });
    const page = await lab.visitor(undefined, PHONE);
    await page.goto(lab.address(open, "/latest"));
    await fits(page);
    await fillLoginForm(page, viewer.email, viewer.password);
    await expect(page.getByText("GET /latest")).toBeVisible();

    await page.goto(lab.address(closed));
    await page.getByRole("button", { name: "Ask for access" }).tap();
    await expect(page.getByText("An admin has been asked.")).toBeVisible();
    await fits(page);

    await page.goto("/apps");
    await expect(page.getByRole("link", { name: open.name })).toBeVisible();
    await fits(page);
  });

  test("an admin publishes a service, shares it and pauses it", async ({ lab }) => {
    const app = await lab.app("Pocket");
    await lab.domainRecord();
    const page = await lab.visitor({ email: ADMIN_EMAIL, password: ADMIN_PASSWORD }, PHONE);
    await page.goto("/overview");
    await mainNavigation(page).getByRole("link", { name: "Services" }).tap();
    await page.getByRole("button", { name: "New service" }).tap();
    const form = page.getByRole("dialog", { name: "New service" });
    await form.getByLabel("Name", { exact: true }).fill("Pocket");
    await form.getByLabel("Subdomain", { exact: true }).fill("pocket");
    await form.getByRole("combobox", { name: "Domain" }).tap();
    await page.getByRole("option", { name: lab.domain }).tap();
    await form.getByLabel("Host", { exact: true }).fill("127.0.0.1");
    await form.getByLabel("Port", { exact: true }).fill(String(app.port));
    await fits(page);
    await form.getByRole("button", { name: "Create", exact: true }).tap();
    await expect(page.getByRole("heading", { name: "Pocket" })).toBeVisible();
    const id = new URL(page.url()).searchParams.get("id");
    lab.onEnd(() => lab.api.delete(`/services/${id}`));
    await fits(page);

    await page.getByRole("button", { name: "Share", exact: true }).tap();
    await page.getByRole("button", { name: "Create link" }).tap();
    const link = await page.getByRole("dialog", { name: "Share Pocket" }).locator("code").innerText();
    await fits(page);
    await page.getByRole("button", { name: "Done" }).tap();
    const guest = await lab.visitor(undefined, PHONE);
    await guest.goto(link);
    await fits(guest);
    await guest.getByRole("button", { name: "Open", exact: true }).tap();
    await expect(guest.getByRole("heading", { name: "Pocket" })).toBeVisible();

    await page.getByRole("button", { name: "Actions for Pocket" }).tap();
    await page.getByRole("menuitem", { name: "Pause" }).tap();
    await expect.poll(async () => (await guest.reload())?.status()).toBe(503);
    await fits(guest);
  });
});
