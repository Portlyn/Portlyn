"use client";

import { Button, LinkButton } from "@/components/ui/button";
import { toast } from "@/components/ui/toast";
import { apiFetch } from "@/lib/api";
import { changedFields, fixOf, limitsOf, refusalText } from "@/lib/limits";
import type { AccessLogEntry, Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

/** The change that would have let this visitor in, as a button. */
export function RefusalFix({ entry }: { entry: AccessLogEntry }) {
  if (entry.reason === "no_country_database") {
    return <LinkButton href="/settings?area=network">Open settings</LinkButton>;
  }
  return entry.service_id && refusalText(entry) ? <ServiceFix entry={entry} /> : null;
}

function ServiceFix({ entry }: { entry: AccessLogEntry }) {
  const path = `/api/v1/services/${entry.service_id}`;
  const service = useResource(() => apiFetch<Service>(path), "The service could not be loaded.");
  const { busy, run } = useAction();
  if (!service.data) return null;

  const limits = limitsOf(service.data);
  const fix = fixOf({ ...entry, ip: entry.remote_addr }, limits);
  if (!fix) return null;

  const apply = async () => {
    const changed = changedFields(limits, { ...limits, ...fix.change });
    if (await run(() => apiFetch(path, { method: "PATCH", body: JSON.stringify(changed) }), "The service could not be saved.")) {
      toast.success("Saved.");
      await service.reload();
    }
  };
  return (
    <Button busy={busy} onClick={() => void apply()}>
      {fix.label}
    </Button>
  );
}
