import { describe, expect, it } from "vitest";

import { askForCode, authMessage, ssoMessage } from "@/components/auth/messages";
import { ApiError } from "@/lib/api";
import { chooseLanguage } from "@/lib/language";

describe("messages on the sign-in pages", () => {
  it("explains known errors and keeps unknown ones readable", () => {
    expect(authMessage(new ApiError("invalid route pin", 401, "invalid_pin"), "Failed.")).toBe("Wrong PIN.");
    expect(authMessage(new ApiError("something else", 400, "other"), "Failed.")).toBe("Something else.");
    expect(authMessage(new TypeError("fetch failed"), "Failed.")).toBe("Failed.");
    expect(authMessage(new DOMException("timed out", "NotAllowedError"), "Failed.")).toBe("The passkey prompt was closed.");
  });

  it("explains a refused provider in the language of the page", async () => {
    const linked = new ApiError("oidc account cannot be linked automatically", 403, "oidc_link_denied");
    const refused = new ApiError("access_denied", 0, "provider_refused");
    expect(ssoMessage(linked)).toContain("under Account and security.");
    expect(ssoMessage(refused)).toBe("The provider answered: access_denied");
    expect(ssoMessage(new ApiError("the address answers without a configuration", 502, "provider_no_discovery"))).toBe("The address answers without a configuration.");
    await chooseLanguage("de", true);
    expect(ssoMessage(linked)).toContain("unter Konto und Sicherheit.");
    expect(ssoMessage(new ApiError("", 0, "sign_in_failed"))).toBe("Die Anmeldung konnte nicht abgeschlossen werden.");
    await chooseLanguage("en", true);
  });

  it("answers the same for addresses with and without access", async () => {
    const refused = (code: string) => askForCode(() => Promise.reject(new ApiError("refused", 403, code)));
    await expect(askForCode(async () => ({}))).resolves.toBeUndefined();
    for (const code of ["email_domain_not_allowed", "smtp_delivery_failed"]) {
      await expect(refused(code)).resolves.toBeUndefined();
    }
    for (const code of ["validation_error", "smtp_not_configured", "otp_disabled", "rate_limited"]) {
      await expect(refused(code)).rejects.toThrow("refused");
    }
  });
});
