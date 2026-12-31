"use client";

import { type ReactNode, useState } from "react";

import { AuthFrame, type FrameLook } from "@/components/auth/frame";
import { requireReturnTarget } from "@/components/auth/route-target";
import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Form, PasswordField } from "@/components/ui/field";
import { Notice } from "@/components/ui/notice";
import { verifyRoutePIN } from "@/lib/auth";
import { ownText } from "@/lib/auth-ui";
import { useT } from "@/lib/language";
import type { RouteAuthService } from "@/lib/types";

export interface RouteViewProps {
  look: FrameLook;
  service: RouteAuthService;
  returnTo: string | null;
  title: ReactNode;
  note: ReactNode;
  message: ReactNode;
}

export function RoutePin({ look, service, returnTo, title, note, message }: RouteViewProps) {
  const t = useT();
  const { busy, error, setError, run } = useSubmit();
  const [pin, setPin] = useState("");

  const open = async () => {
    const target = requireReturnTarget(service, returnTo).toString();
    const response = await verifyRoutePIN(service.id, pin, target);
    window.location.assign(response.bridge_url || target);
  };

  return (
    <AuthFrame {...look} title={title} note={note}>
      {message}
      <Form onSubmit={() => (pin ? void run("pin", open, t("service.pinFailed")) : setError(t("service.pinEnter")))}>
        <PasswordField
          label={t("service.pin")}
          name="route-pin"
          autoComplete="off"
          hint={service.access_method_config?.hint}
          value={pin}
          onChange={setPin}
          large
          autoFocus
        />
        {error ? <Notice>{error}</Notice> : null}
        <Button type="submit" variant="primary" wide busy={busy !== null}>
          {ownText(look.ui, "route_pin_label", t("service.open"))}
        </Button>
      </Form>
    </AuthFrame>
  );
}
