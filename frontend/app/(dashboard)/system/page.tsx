"use client";

import { SystemFacts } from "@/components/system/system-facts";
import { LoadingRows } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel } from "@/components/ui/panel";
import { apiFetch } from "@/lib/api";
import type { BackupStatus, SystemOverview, TunnelSettings, UpdateStatus } from "@/lib/types";
import { useResource } from "@/lib/use-resource";

export default function SystemPage() {
  const { data, error, reload } = useResource(
    () =>
      Promise.all([
        apiFetch<SystemOverview>("/api/v1/system/overview"),
        apiFetch<TunnelSettings>("/api/v1/tunnel/settings"),
        apiFetch<UpdateStatus>("/api/v1/system/update"),
        apiFetch<BackupStatus>("/api/v1/system/backups")
      ]),
    "The state of the system could not be loaded.",
    30_000
  );

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {data ? (
        <SystemFacts overview={data[0]} tunnel={data[1]} update={data[2]} backups={data[3]} />
      ) : error ? null : (
        <Panel>
          <LoadingRows rows={6} />
        </Panel>
      )}
    </PageStack>
  );
}
