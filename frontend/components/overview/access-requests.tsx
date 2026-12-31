"use client";

import { useState } from "react";

import { AppIcon } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { apiFetch } from "@/lib/api";
import { cx } from "@/lib/cx";
import { formatRelative } from "@/lib/format";
import type { AccessRequest } from "@/lib/people";
import { fileOf, useSetupFile } from "@/lib/setup-file";
import type { Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import styles from "./overview.module.css";

export function AccessRequests({
  requests,
  services,
  onAnswered
}: {
  requests: AccessRequest[];
  services: Service[];
  onAnswered: () => Promise<void>;
}) {
  const [answering, setAnswering] = useState<number | null>(null);
  const setup = useSetupFile();
  const { busy, run } = useAction();

  const answer = async (request: AccessRequest, action: "allow" | "refuse") => {
    setAnswering(request.id);
    await run(() => apiFetch(`/api/v1/access-requests/${request.id}/${action}`, { method: "POST" }), "The request could not be answered.");
    await onAnswered();
    setAnswering(null);
  };

  return requests.map((request) => {
    const name = request.user_name || request.user_email;
    const service = services.find((item) => item.id === request.service_id);
    const file = fileOf(setup, "services", request.service_id);
    const waits = busy && answering === request.id;
    return (
      <div key={request.id} className={cx(styles.item, styles.asked)}>
        <AppIcon hints={[request.service_name, service?.target_url ?? ""]} />
        <div>
          <strong>
            {name} asks for {request.service_name}
          </strong>
          <span>{[request.user_name && request.user_email, formatRelative(request.created_at), file && `allow it in ${file}`].filter(Boolean).join(", ")}</span>
        </div>
        <Button disabled={waits} aria-label={`Refuse ${name}`} onClick={() => void answer(request, "refuse")}>
          Refuse
        </Button>
        <Button variant="primary" busy={waits} disabled={Boolean(file)} aria-label={`Allow ${name}`} onClick={() => void answer(request, "allow")}>
          Allow
        </Button>
      </div>
    );
  });
}
