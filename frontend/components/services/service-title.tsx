"use client";

import { IconDownload, IconPencil, IconPlayerPause, IconPlayerPlay, IconRefresh, IconTrash, IconUserCheck } from "@tabler/icons-react";

import { AppIcon } from "@/components/ui/app-icon";
import { Button, ExternalButton } from "@/components/ui/button";
import { toast } from "@/components/ui/toast";
import { apiDownload } from "@/lib/api";
import { RowMenu } from "@/components/ui/menu";
import { Panel } from "@/components/ui/panel";
import { effectiveSource, whoOf } from "@/lib/service-access";
import { serviceHostname, servicePublicURL } from "@/lib/service-host";
import type { Service } from "@/lib/types";
import styles from "./services.module.css";

async function downloadService(id: number) {
  try {
    await apiDownload(`/api/v1/setup-file/export?service_id=${id}`, {}, "service.yaml");
  } catch (error) {
    toast.error(error, "The service could not be downloaded.");
  }
}

export function ServiceTitle({
  service,
  onEdit,
  onShare,
  onToggle,
  onApply,
  onDelete
}: {
  service: Service;
  onEdit: () => void;
  onShare: () => void;
  onToggle: () => void;
  onApply: () => void;
  onDelete: () => void;
}) {
  const url = servicePublicURL(service);
  return (
    <Panel>
      <div className={styles.title}>
        <AppIcon large hints={[service.name, serviceHostname(service)]} />
        <div>
          <h1>{service.name}</h1>
          <span className="muted">
            {serviceHostname(service)}
            {service.path === "/" ? "" : service.path}
          </span>
        </div>
        <div className={styles.buttons}>
          {url ? <ExternalButton href={url}>Open</ExternalButton> : null}
          {url && whoOf(effectiveSource(service)) !== "public" ? <Button onClick={onShare}>Share</Button> : null}
          <RowMenu
            label={`Actions for ${service.name}`}
            entries={[
              { label: "Name and address", icon: <IconPencil />, onSelect: onEdit },
              { label: "Download as file", icon: <IconDownload />, onSelect: () => void downloadService(service.id) },
              { label: "Test access", icon: <IconUserCheck />, href: `/access-tester?service=${service.id}` },
              { label: "Apply again", icon: <IconRefresh />, onSelect: onApply },
              {
                label: service.enabled ? "Pause" : "Resume",
                icon: service.enabled ? <IconPlayerPause /> : <IconPlayerPlay />,
                onSelect: onToggle
              },
              "line",
              { label: "Delete", icon: <IconTrash />, danger: true, onSelect: onDelete }
            ]}
          />
        </div>
      </div>
    </Panel>
  );
}
