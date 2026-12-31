"use client";

import { useEffect, useState } from "react";

import { authMessage } from "@/components/auth/messages";
import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { apiFetch } from "@/lib/api";
import { type TextKey, useT } from "@/lib/language";
import type { OwnAccessRequest } from "@/lib/people";

const PATH = "/api/v1/me/access-requests";

const answers: Record<OwnAccessRequest["status"], TextKey> = { open: "ask.open", refused: "ask.refused", allowed: "ask.allowed" };

/** For somebody who is signed in, but not let into a service. */
export function AskForAccess({ serviceID }: { serviceID: number }) {
  const t = useT();
  const [status, setStatus] = useState<OwnAccessRequest["status"] | "none" | null>(null);
  const [failed, setFailed] = useState<unknown>(null);
  const { busy, error, run } = useSubmit();

  useEffect(() => {
    apiFetch<OwnAccessRequest[]>(PATH)
      .then((requests) => setStatus(requests.find((request) => request.service_id === serviceID)?.status ?? "none"))
      .catch(setFailed);
  }, [serviceID]);

  const ask = () =>
    run(
      "ask",
      async () => {
        const answer = await apiFetch<OwnAccessRequest>(PATH, { method: "POST", body: JSON.stringify({ service_id: serviceID }) });
        setStatus(answer.status);
      },
      t("ask.failed")
    );

  if (failed || error) {
    return <Notice>{error ?? authMessage(failed, t("service.noAnswer"))}</Notice>;
  }
  if (status === null) {
    return null;
  }
  return status === "none" ? (
    <Button variant="primary" wide busy={busy !== null} onClick={() => void ask()}>
      {t("ask.button")}
    </Button>
  ) : (
    <Notice tone="plain">{t(answers[status])}</Notice>
  );
}
