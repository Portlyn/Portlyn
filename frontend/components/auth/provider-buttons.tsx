"use client";

import { IconBrandGithub, IconBrandGoogle, IconBrandWindows, IconKey } from "@tabler/icons-react";

import { ssoMessage } from "@/components/auth/messages";
import { Button } from "@/components/ui/button";
import { startProviderLogin } from "@/lib/auth";
import { ssoLabel } from "@/lib/auth-ui";
import type { OfferedProvider, ProviderKind } from "@/lib/sign-in-providers";
import type { AuthUISettings } from "@/lib/types";

const icons: Partial<Record<ProviderKind, typeof IconKey>> = {
  google: IconBrandGoogle,
  microsoft: IconBrandWindows,
  github: IconBrandGithub
};

export function ProviderIcon({ kind }: { kind: ProviderKind }) {
  const Icon = icons[kind] ?? IconKey;
  return <Icon />;
}

/** One button for each way to sign in elsewhere. */
export function ProviderButtons({
  providers,
  ui,
  label,
  next,
  primary,
  busy,
  run
}: {
  providers: OfferedProvider[];
  ui: AuthUISettings;
  label: "login_oidc_label" | "route_oidc_label";
  /** Path on this host to return to. */
  next: string;
  primary: boolean;
  busy: string | null;
  run: (name: string, action: () => Promise<unknown>, failure: string) => Promise<unknown>;
}) {
  return providers.map((provider) => (
    <Button
      key={provider.id}
      wide
      variant={primary ? "primary" : "default"}
      busy={busy === `provider-${provider.id}`}
      onClick={() =>
        void run(
          `provider-${provider.id}`,
          () =>
            startProviderLogin(provider.id, next).catch((err) => {
              throw new Error(ssoMessage(err));
            }),
          "The provider could not be opened."
        )
      }
    >
      <ProviderIcon kind={provider.kind} />
      {ssoLabel(ui, label, provider.name, providers.length === 1)}
    </Button>
  ));
}
