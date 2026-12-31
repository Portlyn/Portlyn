import { ADMIN_EMAIL } from "./helpers";
import { expect, liveOnly, liveReason, test } from "./support/lab";
import { startProvider } from "./support/provider";

test.describe("ways to sign in", () => {
  test.skip(liveOnly, liveReason);

  test("single sign-on is set up, tested and used", async ({ admin, lab }) => {
    const email = `mia-${lab.tag}@family.test`;
    const provider = await startProvider("portlyn", "client-secret", { sub: lab.tag, email, name: "Mia" });
    lab.onEnd(provider.close);
    const label = `Family ${lab.tag}`;
    lab.onEnd(async () => {
      for (const item of (await lab.api.get("/sign-in-providers")).items) await lab.api.delete(`/sign-in-providers/${item.id}`);
      for (const user of await lab.api.get("/users")) if (user.email === email) await lab.api.delete(`/users/${user.id}`);
    });

    await admin.goto("/settings?area=sso");
    await admin.getByRole("button", { name: "New provider" }).click();
    const form = admin.getByRole("dialog", { name: "New provider" });
    await form.getByRole("combobox", { name: "Provider" }).click();
    await admin.getByRole("option", { name: "Other" }).click();
    await form.getByLabel("Name", { exact: true }).fill(label);
    await form.getByLabel("Address", { exact: true }).fill(provider.issuer);
    await form.getByRole("switch", { name: "Is in my own network" }).click();
    await form.getByLabel("Client ID").fill("portlyn");
    await form.getByLabel("Client secret", { exact: true }).fill("client-secret");
    await form.getByRole("radio", { name: "Everybody the provider lets in" }).click();
    await form.getByRole("button", { name: "Create" }).click();

    await admin.getByRole("dialog", { name: `${label} is set up` }).getByRole("button", { name: "Test sign-in" }).click();
    const result = admin.getByRole("dialog", { name: `Test of ${label}` });
    await expect(result).toContainText(`Gets a new account for ${email}`);
    await result.getByRole("button", { name: "Close" }).last().click();
    expect((await lab.api.get<{ email: string }[]>("/users")).map((user) => user.email)).not.toContain(email);

    const service = await lab.service("Calendar", await lab.app("Dates"));
    const page = await lab.visitor();
    await page.goto(lab.address(service, "/week"));
    await page.getByRole("link", { name: label }).or(page.getByRole("button", { name: label })).click();
    await expect(page.getByText("GET /week")).toBeVisible();
    await page.goto("/apps");
    await expect(page.getByRole("link", { name: "Calendar" })).toBeVisible();
  });

  test("an email code signs in, in German", async ({ lab, mail }) => {
    const viewer = await lab.account();
    const page = await lab.visitor(undefined, { locale: "de-DE" });
    await page.goto("/login");
    await expect(page.getByRole("button", { name: "Anmelden", exact: true })).toBeVisible();
    await page.getByRole("button", { name: /Code/ }).click();
    await page.getByLabel("E-Mail", { exact: true }).fill(viewer.email);
    await page.getByRole("button", { name: /Code/ }).first().click();
    await expect(page.getByRole("group", { name: "Code" })).toBeVisible();
    await expect.poll(() => mail.to(viewer.email).length).toBe(1);
    const [message] = mail.to(viewer.email);
    expect(message.subject).toBe("Dein Anmeldecode");
    await page.keyboard.type(/^[A-Z2-7]{8}$/m.exec(message.text)?.[0] ?? message.text);
    await expect(page).toHaveURL(/\/apps/);
    await expect(page.getByText("Für dich ist noch nichts freigegeben.")).toBeVisible();
    expect(await page.locator("html").getAttribute("lang")).toBe("de");
  });

  test("a password in German", async ({ lab }) => {
    const page = await lab.visitor(undefined, { locale: "de-DE" });
    await page.goto("/login");
    await page.getByLabel("E-Mail", { exact: true }).fill(ADMIN_EMAIL);
    await page.getByLabel("Passwort", { exact: true }).fill("falsches Passwort");
    await page.getByRole("button", { name: "Anmelden", exact: true }).click();
    await expect(page.getByText("E-Mail-Adresse oder Passwort ist falsch.")).toBeVisible();
    await expect(page).toHaveURL(/\/login/);
  });
});
