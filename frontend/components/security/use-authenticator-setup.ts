"use client";

import QRCode from "qrcode";
import { useEffect, useRef, useState } from "react";

import { useSubmit } from "@/components/auth/use-submit";
import { beginMFASetup, enableMFA } from "@/lib/auth";
import { useT } from "@/lib/language";
import type { MFASetup } from "@/lib/types";

/** Asks for a new authenticator key once and turns it on with the first code. */
export function useAuthenticatorSetup(onEnabled: (recoveryCodes: string[]) => void) {
  const t = useT();
  const started = useRef(false);
  const { busy, error, run } = useSubmit();
  const [setup, setSetup] = useState<(MFASetup & { qr: string }) | null>(null);

  const start = () =>
    run(
      "start",
      async () => {
        const response = await beginMFASetup();
        setSetup({ ...response, qr: await QRCode.toDataURL(response.otpauth_url, { margin: 2, width: 200 }) });
      },
      t("app.startFailed")
    );

  useEffect(() => {
    if (!started.current) {
      started.current = true;
      void start();
    }
  }, []);

  const enable = (code: string) =>
    run(
      "enable",
      async () => {
        await enableMFA(code);
        onEnabled(setup?.recovery_codes ?? []);
      },
      t("code.checkFailed")
    );

  return { setup, busy, error, start, enable };
}
