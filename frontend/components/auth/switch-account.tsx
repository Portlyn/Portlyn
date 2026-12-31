"use client";

import { useState } from "react";

import { routeLoginPath } from "@/components/auth/route-target";
import { Button } from "@/components/ui/button";
import { logoutRequest } from "@/lib/auth";

/** Signs out and goes back to the sign-in page of the same service. */
export function SwitchAccount({
  serviceId,
  returnTo,
  variant = "primary"
}: {
  serviceId: string | number;
  returnTo: string | null;
  variant?: "primary" | "default";
}) {
  const [busy, setBusy] = useState(false);
  return (
    <Button
      variant={variant}
      wide
      busy={busy}
      onClick={() => {
        setBusy(true);
        void logoutRequest().then(() => {
          window.location.assign(routeLoginPath(serviceId, returnTo));
          setBusy(false);
        });
      }}
    >
      Switch account
    </Button>
  );
}
