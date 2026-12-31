"use client";

import { useEffect, useState } from "react";

import styles from "@/components/dns-providers/dns-providers.module.css";
import { plural } from "@/components/domains/plural";
import { rootOrSubdomain } from "@/components/domains/name-state";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Checkbox } from "@/components/ui/field";
import { Status } from "@/components/ui/status";
import { apiFetch } from "@/lib/api";
import type { DNSProvider, Domain } from "@/lib/types";
import { useAction } from "@/lib/use-action";

/** After signing in at a provider: its domains, the new ones can be added right away. */
export function ZonesDialog({
  open,
  onClose,
  provider,
  domains,
  onAdded
}: {
  open: boolean;
  onClose: () => void;
  provider: DNSProvider | null;
  domains: Domain[];
  onAdded: () => Promise<unknown>;
}) {
  const zones = provider?.zones ?? [];
  const known = (zone: string) => domains.some((domain) => domain.name === zone || domain.name.endsWith(`.${zone}`));
  const fresh = zones.filter((zone) => !known(zone));
  const [chosen, setChosen] = useState<string[]>([]);
  const { busy, run } = useAction();

  useEffect(() => {
    if (open) setChosen([]);
  }, [open]);

  const add = async () => {
    const added = await run(async () => {
      for (const name of chosen) {
        await apiFetch("/api/v1/domains", {
          method: "POST",
          body: JSON.stringify({ name, type: rootOrSubdomain(name), dns_provider_id: provider?.id })
        });
      }
    }, "The domains could not be added.");
    await onAdded();
    if (added) onClose();
  };

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={provider?.name}
      footer={
        <>
          <Button onClick={onClose}>Close</Button>
          {fresh.length > 0 ? (
            <Button variant="primary" busy={busy} disabled={chosen.length === 0} onClick={() => void add()}>
              {chosen.length > 0 ? `Add ${plural(chosen.length, "domain")}` : "Add domains"}
            </Button>
          ) : null}
        </>
      }
    >
      <div className={styles.result}>
        {provider?.last_test_status === "unverified" ? (
          <Status tone="wait">{provider.last_test_error}</Status>
        ) : (
          <Status tone="ok">Signed in</Status>
        )}
        {zones.map((zone) => (
          <Checkbox
            key={zone}
            label={zone}
            hint={known(zone) ? "Already here" : undefined}
            checked={known(zone) || chosen.includes(zone)}
            disabled={known(zone)}
            onChange={(checked) => setChosen(checked ? [...chosen, zone] : chosen.filter((item) => item !== zone))}
          />
        ))}
      </div>
    </Dialog>
  );
}
