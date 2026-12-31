import { describe, expect, it } from "vitest";

import { describeAgent, sessionState, signInLabel } from "@/components/users/users";
import type { SessionInfo, User } from "@/lib/types";

describe("describeAgent", () => {
  it("names browser and system", () => {
    expect(describeAgent("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36")).toBe(
      "Chrome on Linux"
    );
    expect(
      describeAgent("Mozilla/5.0 (Windows NT 10.0; Win64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0")
    ).toBe("Edge on Windows");
    expect(
      describeAgent("Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) AppleWebKit/605.1 (KHTML, like Gecko) Version/19.0 Safari/604.1")
    ).toBe("Safari on iPhone");
  });

  it("keeps the name of other programs", () => {
    expect(describeAgent("curl/8.17.0")).toBe("curl");
    expect(describeAgent("")).toBe("Unknown browser");
  });
});

describe("signInLabel", () => {
  it("lists the ways to sign in", () => {
    const user = { auth_provider: "oidc", sign_in_providers: ["Google", "Home"] } as User;
    expect(signInLabel(user)).toBe("Google, Home");
    expect(signInLabel({ ...user, auth_provider: "local", sign_in_providers: ["Home"] })).toBe("Password, Home");
    expect(signInLabel({ ...user, sign_in_providers: undefined })).toBe("Nothing, the provider is gone");
    expect(signInLabel({ auth_provider: "local" } as User)).toBe("Password");
  });
});

describe("sessionState", () => {
  it("tells ended sessions apart", () => {
    const now = new Date("2026-12-30T12:00:00Z").getTime();
    const session = { expires_at: "2026-12-31T12:00:00Z", revoked_at: null } as SessionInfo;
    expect(sessionState(session, now)).toBe("active");
    expect(sessionState({ ...session, expires_at: "2026-12-29T12:00:00Z" }, now)).toBe("expired");
    expect(sessionState({ ...session, revoked_at: "2026-12-30T10:00:00Z" }, now)).toBe("revoked");
  });
});
