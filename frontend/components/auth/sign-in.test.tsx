import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";

import { SignIn } from "@/components/auth/sign-in";
import { mergeAuthUI } from "@/lib/auth-ui";

afterEach(cleanup);

it.each([true, false])("offers a passkey only where it works: %s", (here) => {
  const ui = mergeAuthUI();
  const config = { oidc_enabled: false, oidc_label: "SSO", otp_enabled: false, local_login_disabled: false, passkeys_here: here, ui };
  render(<SignIn look={{ ui }} config={config} title="Sign in" submitLabel="Sign in" ssoLabel="SSO" ssoNext="/overview" onSignedIn={() => undefined} />);
  expect(screen.queryAllByRole("button", { name: "Use a passkey" })).toHaveLength(here ? 1 : 0);
});
