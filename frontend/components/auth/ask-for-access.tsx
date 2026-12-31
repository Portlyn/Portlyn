"use client";

import { useEffect, useState } from "react";

import { authMessage } from "@/components/auth/messages";
import { useSubmit } from "@/components/auth/use-submit";
import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { apiFetch } from "@/lib/api";
import type { OwnAccessRequest } from "@/lib/people";

const PATH = "/api/v1/me/access-requests";

const answers = {
  open: "An admin has been asked. Try again later.",
  refused: "Your request was refused.",
  allowed: "You have access now."
};

/** For somebody who is signed in, but not let into a service. */
export function AskForAccess({ serviceID }: { serviceID: number }) {
  const [status, setStatus] = useState<OwnAccessRequest["status"] | "none" | null>(null);
  const [failed, setFailed] = useState<string | null>(null);
  const { busy, error, run } = useSubmit();

  useEffect(() => {
    apiFetch<OwnAccessRequest[]>(PATH)
      .then((requests) => setStatus(requests.find((request) => request.service_id === serviceID)?.status ?? "none"))
      .catch((err) => setFailed(authMessage(err, "The server did not answer.")));
  }, [serviceID]);

  const ask = () =>
    run(
      "ask",
      async () => {
        const answer = await apiFetch<OwnAccessRequest>(PATH, { method: "POST", body: JSON.stringify({ service_id: serviceID }) });
        setStatus(answer.status);
      },
      "Your request could not be sent."
    );

  if (failed || error) {
    return <Notice>{failed ?? error}</Notice>;
  }
  if (status === null) {
    return null;
  }
  return status === "none" ? (
    <Button variant="primary" wide busy={busy !== null} onClick={() => void ask()}>
      Ask for access
    </Button>
  ) : (
    <Notice tone="plain">{answers[status]}</Notice>
  );
}
