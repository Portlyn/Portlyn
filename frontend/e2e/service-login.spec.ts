import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";

import { type APIRequestContext, type BrowserContext, expect, test } from "@playwright/test";

import { ADMIN_EMAIL, ADMIN_PASSWORD, fillLoginForm, liveOnly, liveReason, signInExpectingSuccess } from "./helpers";

const DOMAIN = "apps.localhost";
const VIEWER = "viewer@example.test";

/** Shows what reaches an app behind the proxy. */
function startApp() {
  const server = createServer((request, response) => {
    response.setHeader("Content-Type", "text/html");
    const seen = [`${request.method} ${request.url}`, request.headers.authorization ?? "no header"].map(encodeURIComponent);
    response.end(`<h1></h1><p></p><script>
      document.querySelector("h1").textContent = decodeURIComponent("${seen[0]}");
      document.querySelector("p").textContent = decodeURIComponent("${seen[1]}");
    </script>`);
  });
  return new Promise<Server>((resolve) => server.listen(0, "127.0.0.1", () => resolve(server)));
}

async function api(context: BrowserContext, method: string, path: string, data?: unknown) {
  const csrf = (await context.cookies()).find((cookie) => cookie.name === "portlyn_csrf")?.value ?? "";
  const response = await (context.request as APIRequestContext).fetch(`/api/v1${path}`, { method, data, headers: { "X-CSRF-Token": csrf } });
  expect(response.ok(), `${method} ${path}: ${await response.text()}`).toBe(true);
  return response.status() === 204 ? null : response.json();
}

test.describe("signing in for a service", () => {
  test.skip(liveOnly, liveReason);
  test.describe.configure({ mode: "serial" });

  let app: Server;
  let admin: BrowserContext;
  let port: string;
  const services: { id: number }[] = [];
  let domain: { id: number };
  let viewer: { id: number };

  test.beforeAll(async ({ browser }) => {
    app = await startApp();
    admin = await browser.newContext();
    const page = await admin.newPage();
    await signInExpectingSuccess(page);
    port = new URL(page.url()).port;
    domain = await api(admin, "POST", "/domains", { name: DOMAIN, type: "root" });
    const base = {
      domain_id: domain.id,
      target_url: `http://127.0.0.1:${(app.address() as AddressInfo).port}`,
      tls_mode: "offload",
      path: "/"
    };
    const open = { access_mode: "public", allowed_roles: [], allowed_groups: [] };
    const account = { ...open, access_mode: "authenticated" };
    for (const service of [
      { name: "Wiki", subdomain: "wiki", path: "/docs", access_policy: account },
      { name: "Site", subdomain: "site", access_policy: open, access_rules: [{ action: "authenticate", paths: ["/admin"] }] },
      { name: "Safe", subdomain: "safe", access_policy: account, access_method: "pin", access_method_config: { pin: "4711" } }
    ]) {
      services.push(await api(admin, "POST", "/services", { ...base, ...service }));
    }
    viewer = await api(admin, "POST", "/users", { email: VIEWER, password: "InitialPassword!2026", role: "viewer" });
  });

  test.afterAll(async () => {
    for (const service of services) {
      await api(admin, "DELETE", `/services/${service.id}`);
    }
    await api(admin, "DELETE", `/domains/${domain.id}`);
    await api(admin, "DELETE", `/users/${viewer.id}`);
    await admin.close();
    app.close();
  });

  test("leads back to the page that was opened", async ({ page }) => {
    const address = `http://wiki.${DOMAIN}:${port}/docs/page?tab=2&q=a%20b#part`;
    await page.goto(address);
    await expect(page.getByRole("heading", { name: "Sign in to Wiki" })).toBeVisible();
    await fillLoginForm(page, ADMIN_EMAIL, ADMIN_PASSWORD);
    await expect(page.getByRole("heading", { name: "GET /page?tab=2&q=a%20b" })).toBeVisible({ timeout: 15_000 });
    expect(page.url()).toBe(address);

    const header = await page.evaluate(async () => (await fetch("/docs/api", { headers: { Authorization: "Bearer app-token" } })).text());
    expect(header).toContain(encodeURIComponent("Bearer app-token"));
  });

  test("answers scripts with a status", async ({ request }) => {
    const refused = await request.get(`http://127.0.0.1:${port}/docs/api`, {
      headers: { Host: `wiki.${DOMAIN}`, Accept: "application/json" },
      maxRedirects: 0
    });
    expect(refused.status()).toBe(401);
    expect((await refused.json()).error.code).toBe("unauthorized");
  });

  test("protects one path of a public site", async ({ page }) => {
    await page.goto(`http://site.${DOMAIN}:${port}/`);
    await expect(page.getByRole("heading", { name: "GET /" })).toBeVisible();
    await page.goto(`http://site.${DOMAIN}:${port}/admin/users`);
    await fillLoginForm(page, ADMIN_EMAIL, ADMIN_PASSWORD);
    await expect(page.getByRole("heading", { name: "GET /admin/users" })).toBeVisible({ timeout: 15_000 });
  });

  test("asks for the new PIN after it was changed", async ({ page }) => {
    const address = `http://safe.${DOMAIN}:${port}/album?id=3`;
    const enter = async (pin: string) => {
      await page.getByLabel("PIN", { exact: true }).fill(pin);
      await page.getByRole("button", { name: "Open", exact: true }).click();
    };
    await page.goto(address);
    await enter("4711");
    await expect(page.getByRole("heading", { name: "GET /album?id=3" })).toBeVisible({ timeout: 15_000 });

    await api(admin, "PATCH", `/services/${services[2].id}`, { access_method_config: { pin: "0815" } });
    await page.goto(address);
    await enter("4711");
    await expect(page.getByText("Wrong PIN.")).toBeVisible();
    await enter("0815");
    await expect(page.getByRole("heading", { name: "GET /album?id=3" })).toBeVisible({ timeout: 15_000 });
  });

  test("opens every app from the list", async ({ page, context }) => {
    await page.goto("/login");
    await expect(page.getByLabel("Email", { exact: true })).toBeVisible();
    await api(context, "POST", "/auth/login", { email: VIEWER, password: "InitialPassword!2026" });
    await api(context, "POST", "/me/account-setup", { email: VIEWER, password: ADMIN_PASSWORD });
    await page.goto("/");
    await expect(page.getByRole("heading", { name: "Your apps" })).toBeVisible({ timeout: 15_000 });
    await expect(page.getByText(`wiki.${DOMAIN}`)).toBeVisible();
    for (const name of ["Site", "Wiki"]) {
      const opened = page.waitForEvent("popup");
      await page.getByRole("link", { name: `${name} ${name.toLowerCase()}.${DOMAIN}` }).click();
      const tab = await opened;
      await expect(tab.getByRole("heading", { name: /^GET \// })).toBeVisible({ timeout: 15_000 });
      expect(new URL(tab.url()).host).toBe(`${name.toLowerCase()}.${DOMAIN}:${port}`);
      await tab.close();
    }
  });
});
