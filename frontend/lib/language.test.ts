import { act, cleanup, render, screen } from "@testing-library/react";
import { createElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "@/lib/api";
import { authMessage } from "@/components/auth/messages";
import { mergeAuthUI, ownText } from "@/lib/auth-ui";
import { adoptLanguage, chooseLanguage, chosenLanguage, loadSpeech, pickLanguage, setAdminArea, t, useT } from "@/lib/language";

const save = vi.fn().mockResolvedValue(undefined);

function Title() {
  return createElement("h1", null, useT()("signIn.title"));
}

describe("language of the pages for visitors", () => {
  beforeEach(async () => {
    save.mockClear();
    await chooseLanguage("en", true);
    window.localStorage.clear();
  });
  afterEach(cleanup);

  it("takes the first language of the browser that there is", () => {
    expect(pickLanguage(["ja", "de-AT", "en"])).toBe("de");
    expect(pickLanguage(["constructor", "sv"])).toBe("en");
  });

  it("changes on the page, is remembered and sets the lang attribute", async () => {
    render(createElement(Title));
    await act(() => chooseLanguage("de", true));
    expect(screen.getByRole("heading")).toHaveTextContent("Anmelden");
    expect(document.documentElement.lang).toBe("de");
    expect(window.localStorage.getItem("portlyn-language")).toBe("de");
    expect(document.cookie).toContain("portlyn_language=de");
  });

  it("keeps the admin area in English", async () => {
    await chooseLanguage("de", true);
    setAdminArea(true);
    expect([t("signIn.title"), document.documentElement.lang, chosenLanguage()]).toEqual(["Sign in", "en", "de"]);
    setAdminArea(false);
    expect(t("signIn.title")).toBe("Anmelden");
  });

  it("follows the account, unless another language was chosen before signing in", async () => {
    await adoptLanguage("fr", save);
    expect(chosenLanguage()).toBe("fr");
    expect(save).not.toHaveBeenCalled();

    await chooseLanguage("it", false);
    await adoptLanguage("fr", save);
    expect(chosenLanguage()).toBe("it");
    expect(save).toHaveBeenCalledWith("it");
    await vi.waitFor(() => expect(window.localStorage.getItem("portlyn-language-new")).toBeNull());
  });

  it("gives accounts without a language the one of the browser", async () => {
    await chooseLanguage("pl", true);
    await adoptLanguage("", save);
    expect(save).toHaveBeenCalledWith("pl");
  });

  it("does not show English messages of the API in other languages", async () => {
    await chooseLanguage("de", true);
    expect(authMessage(new ApiError("invalid route pin", 401, "invalid_pin"), "X")).toBe("Falsche PIN.");
    expect(authMessage(new ApiError("something else", 400, "other"), "Es ging nicht.")).toBe("Es ging nicht.");
  });

  it("prefers own texts for the language over the ones for all", () => {
    const ui = { ...mergeAuthUI({ login_title: "Hello", route_pin_label: "Go" }), own: { login_title: "Login", route_pin_label: " " } };
    expect(ownText(ui, "login_title", "Anmelden")).toBe("Login");
    expect(ownText(ui, "route_pin_label", "Öffnen")).toBe("Go");
  });

  it("writes dates the way the language does", async () => {
    const { date } = await loadSpeech("de");
    expect(date("2026-12-31T12:00:00Z", "Nie")).toContain("31.12.2026");
    expect(date("0001-01-01T00:00:00Z", "Nie")).toBe("Nie");
  });
});
