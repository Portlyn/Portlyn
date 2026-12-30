import { describe, expect, it } from "vitest";

import { askForCode, authMessage } from "@/components/auth/messages";
import { ApiError } from "@/lib/api";

describe("messages on the sign-in pages", () => {
  it("explains known errors and keeps unknown ones readable", () => {
    expect(authMessage(new ApiError("invalid route pin", 401, "invalid_pin"), "Failed.")).toBe("Wrong PIN.");
    expect(authMessage(new ApiError("something else", 400, "other"), "Failed.")).toBe("Something else.");
    expect(authMessage(new TypeError("fetch failed"), "Failed.")).toBe("Failed.");
    expect(authMessage(new DOMException("timed out", "NotAllowedError"), "Failed.")).toBe("The passkey prompt was closed.");
  });

  it("answers the same for addresses with and without access", async () => {
    const refused = (code: string) => askForCode(() => Promise.reject(new ApiError("refused", 403, code)));
    await expect(askForCode(async () => ({}))).resolves.toBeUndefined();
    for (const code of ["email_domain_not_allowed", "rate_limited", "smtp_not_configured", "smtp_delivery_failed", "otp_disabled"]) {
      await expect(refused(code)).resolves.toBeUndefined();
    }
    await expect(refused("validation_error")).rejects.toThrow("refused");
  });
});
