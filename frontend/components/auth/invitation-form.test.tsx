import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { InvitationForm } from "@/components/auth/invitation-form";
import { mergeAuthUI } from "@/lib/auth-ui";
import type { OfferedProvider } from "@/lib/sign-in-providers";

const home: OfferedProvider = { id: 3, name: "Home", kind: "other" };

function show(passwords: boolean, providers: OfferedProvider[]) {
  const config = { providers, otp_enabled: false, local_login_disabled: !passwords, passkeys_here: true, ui: mergeAuthUI() };
  render(<InvitationForm config={config} token="secret" person={{ name: "Lena", email: "lena@example.com", providers }} onSignedIn={vi.fn()} />);
}

describe("accepting an invitation", () => {
  afterEach(cleanup);

  it("offers a password and the providers that know the address", () => {
    show(true, [home]);
    expect(screen.getByRole("button", { name: "Create account" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Continue with Home" })).toBeInTheDocument();
  });

  it("only offers providers while passwords are turned off", () => {
    show(false, [home]);
    expect(screen.getByRole("button", { name: "Continue with Home" })).toBeInTheDocument();
    expect(screen.queryByLabelText("Password")).toBeNull();
    expect(screen.queryByRole("button", { name: "Create account" })).toBeNull();
  });
});
