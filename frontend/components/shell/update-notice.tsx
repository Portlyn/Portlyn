"use client";

import { useEffect, useState } from "react";

import { useAuth } from "@/components/providers";
import { Button, ExternalButton } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { CopyLine } from "@/components/ui/notice";
import { apiFetch } from "@/lib/api";
import type { UpdateStatus } from "@/lib/types";

const REFRESH_MS = 10 * 60 * 1000;

/** Only returns a status when an update is available and the user can install it. */
export function useUpdateStatus() {
  const { user } = useAuth();
  const [status, setStatus] = useState<UpdateStatus | null>(null);
  const isAdmin = user?.role === "admin";
  const setupPending = Boolean((user?.bootstrap_required || user?.must_change_password) && !user?.bootstrap_dismissed);

  useEffect(() => {
    if (!isAdmin || setupPending) return;
    const load = () => {
      apiFetch<UpdateStatus>("/api/v1/system/update")
        .then(setStatus)
        .catch(() => setStatus(null));
    };
    load();
    const timer = window.setInterval(load, REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [isAdmin, setupPending]);

  return status?.update_available && status.latest_version ? status : null;
}

export function UpdateNotice({ status, open, onClose }: { status: UpdateStatus; open: boolean; onClose: () => void }) {
  const docker = status.install_method === "docker";
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={`Portlyn ${status.latest_version}`}
      footer={
        <>
          {status.release_url ? <ExternalButton href={status.release_url}>Release notes</ExternalButton> : null}
          <Button variant="primary" onClick={onClose}>
            Done
          </Button>
        </>
      }
    >
      <p>
        Installed is {status.current_version}. Run this {docker ? "in the folder with your compose file" : "on the server"}:
      </p>
      <br />
      <CopyLine value={docker ? "docker compose pull && docker compose up -d" : "sudo portlyn update"} />
    </Dialog>
  );
}
