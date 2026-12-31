import path from "node:path";

import { ADMIN_PASSWORD, fillLoginForm, skipSetup } from "./helpers";
import { Api, expect, liveOnly, liveReason, test } from "./support/lab";
import { startFreshHub } from "./support/fresh-hub";
import { hubFolder } from "./support/provider";

const OWNER = "owner@example.test";

test.describe("a hub with HTTPS", () => {
  test.skip(liveOnly, liveReason);

  test("is set up, signs people in for a service and shares it", async ({ page, lab, baseURL }) => {
    const hub = await startFreshHub(baseURL!, { cert: path.join(hubFolder, "provider.pem"), key: path.join(hubFolder, "provider.key") });
    lab.onEnd(hub.close);
    const app = await lab.app("Diary");
    await page.goto(hub.setupLink);
    await page.getByLabel("Address of the dashboard").fill(hub.url);
    await page.getByLabel("Email", { exact: true }).fill(OWNER);
    await page.getByLabel("Password", { exact: true }).fill(ADMIN_PASSWORD);
    await page.getByRole("button", { name: "Create account" }).click();
    await expect(page).toHaveURL(/\/overview\/?$/);
    await skipSetup(page);

    const owner = await Api.signIn(hub.url, OWNER);
    const { id: domain } = await owner.post("/domains", { name: lab.domain, type: "root" });
    const base = { domain_id: domain, path: "/", tls_mode: "offload", target_url: app.url, access_policy: { access_mode: "authenticated", allowed_roles: [], allowed_groups: [] } };
    const diary = await owner.post("/services", { ...base, name: "Diary", subdomain: "diary" });
    await owner.post("/services", { ...base, name: "Safe", subdomain: "safe", access_method: "pin", access_method_config: { pin: "4711" } });
    const { url: link } = await owner.post(`/services/${diary.id}/links`, { name: "Mia" });
    const { port } = new URL(hub.url);

    await page.goto(`https://diary.${lab.domain}:${port}/today`);
    await expect(page.getByText("GET /today")).toBeVisible();

    const stranger = await lab.visitor();
    await stranger.goto(`https://diary.${lab.domain}:${port}/today?page=2`);
    await fillLoginForm(stranger, OWNER, ADMIN_PASSWORD);
    await expect(stranger.getByText("GET /today?page=2")).toBeVisible();
    await stranger.goto(`https://safe.${lab.domain}:${port}/gold`);
    await stranger.getByLabel("PIN", { exact: true }).fill("4711");
    await stranger.getByRole("button", { name: "Open", exact: true }).click();
    await expect(stranger.getByText("GET /gold")).toBeVisible();

    const guest = await lab.visitor();
    expect(link).toContain(`https://diary.${lab.domain}:${port}/`);
    await guest.goto(link);
    await guest.getByRole("button", { name: "Open", exact: true }).click();
    await expect(guest.getByRole("heading", { name: "Diary" })).toBeVisible();
    for (const context of [stranger.context(), guest.context()]) {
      const cookies = (await context.cookies()).filter((cookie) => cookie.httpOnly);
      expect(cookies.length).toBeGreaterThan(0);
      expect(cookies.filter((cookie) => !cookie.secure)).toEqual([]);
    }
    await owner.request.dispose();
  });
});
