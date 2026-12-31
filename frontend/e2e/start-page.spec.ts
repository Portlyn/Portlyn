import { expect, liveOnly, liveReason, test } from "./support/lab";
import { askGame, startGameServer } from "./support/game";

test.describe("start page and game servers", () => {
  test.skip(liveOnly, liveReason);

  test("shows the own apps and keeps the pinned ones on top", async ({ lab }) => {
    const app = await lab.app("Inside");
    const viewer = await lab.account();
    await lab.service("Music", app);
    await lab.service("Recipes", app, { people: [viewer.id] });
    await lab.service("Accounting", app, { roles: ["admin"] });
    const page = await lab.visitor(viewer);
    await page.goto("/apps");
    await expect(page.getByRole("link", { name: "Music" })).toBeVisible();
    await expect(page.getByRole("link", { name: "Accounting" })).toHaveCount(0);

    await page.getByRole("button", { name: "Pin Recipes" }).click();
    await expect(page.getByRole("button", { name: "Unpin Recipes" })).toBeVisible();
    await page.reload();
    await expect(page.getByRole("link").filter({ hasText: /Music|Recipes/ }).first()).toContainText("Recipes");

    const opened = page.waitForEvent("popup");
    await page.getByRole("link", { name: "Recipes" }).first().click();
    await expect((await opened).getByRole("heading", { name: "Inside" })).toBeVisible();
  });

  test("a friend joins with a link and only then reaches the game", async ({ admin, lab }) => {
    const game = await startGameServer("Castle");
    lab.onEnd(game.close);
    const listen = lab.port + 10;
    const port = await lab.api.post("/port-forwards", {
      name: "Castle",
      protocol: "tcp",
      listen_port: listen,
      target_host: "127.0.0.1",
      target_port: game.port,
      game: "minecraft-java"
    });
    lab.onEnd(() => lab.api.delete(`/port-forwards/${port.id}`));
    await expect.poll(() => askGame("127.0.0.1", listen)).toContain("Castle");

    await admin.goto("/ports");
    await admin.getByRole("button", { name: "New link" }).click();
    const form = admin.getByRole("dialog", { name: "New link" });
    await form.getByLabel("Name", { exact: true }).fill("Friday");
    await form.getByRole("combobox", { name: "Ports" }).click();
    await admin.getByRole("option", { name: "Castle" }).click();
    await admin.keyboard.press("Escape");
    await form.getByRole("button", { name: "Create link" }).click();
    const created = admin.getByRole("dialog", { name: "Friday" });
    const link = await created.locator("code").innerText();
    await created.getByRole("button", { name: "Done" }).click();
    for (const item of await lab.api.get("/join-links")) lab.onEnd(() => lab.api.delete(`/join-links/${item.id}`));
    await expect.poll(() => askGame("127.0.0.1", listen)).toBe("");

    const friend = await lab.visitor();
    await friend.goto(link.replace("//localhost", "//127.0.0.1"));
    await expect(friend.getByRole("heading", { name: "Join Friday" })).toBeVisible();
    await friend.getByLabel("Your name").fill("Mia");
    await friend.getByRole("button", { name: "Join", exact: true }).click();
    await expect(friend.getByText(`:${listen}`)).toBeVisible();
    await expect(friend.getByText("3 of 8 playing")).toBeVisible();
    await expect.poll(() => askGame("127.0.0.1", listen)).toContain("Castle");

    await admin.reload();
    await admin.getByRole("button", { name: "Actions for Friday" }).click();
    await admin.getByRole("menuitem", { name: "End", exact: true }).click();
    await admin.getByRole("alertdialog").getByRole("button", { name: "End", exact: true }).click();
    await expect.poll(() => askGame("127.0.0.1", listen)).toBe("");
  });

  test("a game server on the start page tells how many play", async ({ lab }) => {
    const game = await startGameServer("Island");
    lab.onEnd(game.close);
    const viewer = await lab.account();
    const port = await lab.api.post("/port-forwards", {
      name: "Island",
      protocol: "tcp",
      listen_port: lab.port + 11,
      target_host: "127.0.0.1",
      target_port: game.port,
      game: "minecraft-java",
      start_page: "some",
      start_page_users: [viewer.id]
    });
    lab.onEnd(() => lab.api.delete(`/port-forwards/${port.id}`));
    const page = await lab.visitor(viewer);
    await page.goto("/apps");
    await expect(page.getByRole("heading", { name: "Game servers" })).toBeVisible();
    await expect(page.getByText("Island")).toBeVisible();
    await expect(page.getByText("3 playing")).toBeVisible({ timeout: 40_000 });
    const other = await lab.visitor(await lab.account("other"));
    await other.goto("/apps");
    await expect(other.getByText("Nothing is shared with you yet.")).toBeVisible();
  });
});
