"use client";

import { useState } from "react";

import { ExposureDrawer } from "@/components/exposure/exposure-drawer";
import { findingsOf, resultOf } from "@/components/exposure/findings";
import { Button } from "@/components/ui/button";
import { Facts, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { apiFetch } from "@/lib/api";
import { formatRelative } from "@/lib/format";
import type { ExposureReport, Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";

export function ExposurePanel({ service, report, onChecked }: { service: Service; report?: ExposureReport; onChecked: () => Promise<void> }) {
  const [open, setOpen] = useState(false);
  const { busy, run } = useAction();
  const result = report ? resultOf(findingsOf(report)) : null;
  const check = async () => {
    if (await run(() => apiFetch(`/api/v1/services/${service.id}/exposure-scan`, { method: "POST" }), "The service could not be checked.")) {
      await onChecked();
    }
  };
  return (
    <Panel>
      <PanelHead title="Exposure">
        {report ? (
          <Button onClick={() => setOpen(true)}>Details</Button>
        ) : (
          <Button busy={busy} onClick={() => void check()}>
            Check
          </Button>
        )}
      </PanelHead>
      <Facts
        narrow
        items={[
          [
            "Result",
            result ? (
              <Status key="result" tone={result.tone}>
                {result.label}
              </Status>
            ) : (
              "Not checked"
            )
          ],
          report ? ["Checked", formatRelative(report.checked_at)] : null
        ]}
      />
      <ExposureDrawer
        service={open ? service : null}
        report={report}
        checking={busy}
        onCheck={() => void check()}
        onClose={() => setOpen(false)}
      />
    </Panel>
  );
}
