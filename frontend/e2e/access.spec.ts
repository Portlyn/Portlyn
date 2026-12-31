import type { Page } from "@playwright/test";

import type { FakeApp } from "./support/app";
import { type Account, expect, liveOnly, liveReason, type Lab, test } from "./support/lab";

type Look = "app" | "sign in" | "no access" | "pin" | "email" | "certificate";

const WAYS: Array<{ who: string; stranger: Look; viewer: Look; member: Look; fill?: (page: Page, group: string) => Promise<void> }> = [
  { who: "Everyone with an account", stranger: "sign in", viewer: "app", member: "app" },
  {
    who: "Only some people or groups",
    stranger: "sign in",
    viewer: "no access",
    member: "app",
    fill: async (page, group) => {
      await page.getByRole("combobox", { name: "People and groups" }).click();
      await page.getByRole("option", { name: group }).click();
      await page.keyboard.press("Escape");
    }
  },
  { who: "People with a code by email", stranger: "email", viewer: "email", member: "email" },
  { who: "People who know a PIN", stranger: "pin", viewer: "pin", member: "pin", fill: (page) => page.getByLabel("PIN", { exact: true }).fill("4711") },
  { who: "Devices with a certificate", stranger: "certificate", viewer: "certificate", member: "certificate" },
  { who: "Anyone, without signing in", stranger: "app", viewer: "app", member: "app" }
];

async function expectLook(page: Page, look: Look, name: string) {
  const shows: Record<Look, () => ReturnType<Page["getByText"]>> = {
    app: () => page.getByRole("heading", { name: "Behind the proxy" }),
    "sign in": () => page.getByLabel("Password", { exact: true }),
    "no access": () => page.getByRole("heading", { name: `You do not have access to ${name}` }),
    pin: () => page.getByLabel("PIN", { exact: true }),
    email: () => page.getByRole("button", { name: "Send code" }),
    certificate: () => page.getByRole("heading", { name: `${name} needs a certificate` })
  };
  await expect(shows[look]()).toBeVisible();
}

test.describe("who gets in", () => {
  test.skip(liveOnly, liveReason);

  let app: FakeApp;
  let people: { lab: Lab; group: string; viewer: Account; member: Account };

  test.beforeEach(async ({ lab, mail }) => {
    expect(mail.port).toBeGreaterThan(0);
    app = await lab.app("Behind the proxy");
    await lab.domainRecord();
    const viewer = await lab.account("viewer");
    const member = await lab.account("member");
    await lab.group("Family", member);
    people = { lab, group: `Family ${lab.tag}`, viewer, member };
  });

  test("every way that the form offers", async ({ admin, lab }) => {
    test.setTimeout(90_000);
    const visitors = { stranger: await lab.visitor(), viewer: await lab.visitor(people.viewer), member: await lab.visitor(people.member) };

    for (const [index, way] of WAYS.entries()) {
      await test.step(way.who, async () => {
        const name = `Way ${index} ${lab.tag}`;
        await admin.goto("/services");
        await admin.getByRole("button", { name: "New service" }).click();
        await admin.getByLabel("Name", { exact: true }).fill(name);
        await admin.getByLabel("Subdomain", { exact: true }).fill(`way${index}`);
        await admin.getByRole("combobox", { name: "Domain" }).click();
        await admin.getByRole("option", { name: lab.domain }).click();
        await admin.getByLabel("Host", { exact: true }).fill("127.0.0.1");
        await admin.getByLabel("Port", { exact: true }).fill(String(app.port));
        await admin.getByRole("radio", { name: way.who }).click();
        await way.fill?.(admin, people.group);
        await admin.getByRole("button", { name: "Create", exact: true }).click();
        await expect(admin.getByRole("heading", { name })).toBeVisible();
        const id = new URL(admin.url()).searchParams.get("id");
        lab.onEnd(() => lab.api.delete(`/services/${id}`));

        const before = app.seen.length;
        for (const [visitor, page] of Object.entries(visitors)) {
          await page.goto(lab.address({ hostname: `way${index}.${lab.domain}` }));
          await expectLook(page, way[visitor as keyof typeof visitors], name);
        }
        const inside = Object.keys(visitors).filter((visitor) => way[visitor as keyof typeof visitors] === "app");
        expect(app.seen.slice(before).map(({ url }) => url)).toEqual(inside.map(() => "/"));
      });
    }
  });

  test("a code by email opens the service", async ({ lab, mail }) => {
    const service = await lab.service("Letters", app, "account", { access_method: "email_code", access_method_config: { allowed_email_domain: "friends.test" } });
    const page = await lab.visitor();
    await page.goto(lab.address(service, "/inbox"));
    const address = `lena-${lab.tag}@friends.test`;
    await page.getByLabel("Email", { exact: true }).fill(address);
    await page.getByRole("button", { name: "Send code" }).click();
    await expect(page.getByRole("textbox", { name: "Code", exact: true })).toBeVisible();
    await expect.poll(() => mail.to(address).length).toBe(1);
    const code = /^[0-9A-Z]{8,}$/m.exec(mail.to(address)[0].text)?.[0];
    expect(code, mail.to(address)[0].text).toBeTruthy();
    await page.getByRole("textbox", { name: "Code", exact: true }).click();
    await page.keyboard.type(code!);
    await expect(page.getByText("GET /inbox")).toBeVisible();

    const refused = `lena-${lab.tag}@elsewhere.test`;
    const other = await lab.visitor();
    await other.goto(lab.address(service));
    await other.getByLabel("Email", { exact: true }).fill(refused);
    await other.getByRole("button", { name: "Send code" }).click();
    await expect(other.getByRole("textbox", { name: "Code", exact: true })).toBeVisible();
    expect(mail.to(refused)).toHaveLength(0);
  });

  test("somebody asks for access and an admin allows it", async ({ admin, lab }) => {
    const service = await lab.service("Photos", app, { roles: ["admin"] });
    const page = await lab.visitor(people.viewer);
    await page.goto(lab.address(service, "/album"));
    await page.getByRole("button", { name: "Ask for access" }).click();
    await expect(page.getByText("An admin has been asked.")).toBeVisible();

    await admin.goto("/overview");
    await admin.getByRole("button", { name: `Allow ${people.viewer.email}` }).click();
    await expect(admin.getByRole("button", { name: `Allow ${people.viewer.email}` })).toHaveCount(0);

    await page.getByRole("button", { name: "Try again" }).click();
    await expect(page.getByText("GET /album")).toBeVisible();
  });
});
