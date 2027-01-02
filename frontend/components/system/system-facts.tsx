import { ExternalButton } from "@/components/ui/button";
import { CopyLine } from "@/components/ui/notice";
import { type Fact, Facts, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import type { BackupStatus, SystemOverview, TunnelSettings, UpdateStatus } from "@/lib/types";
import { SetupPanel } from "@/components/setup-file/setup-panel";
import { BackupPanel } from "./backup-panel";
import { listenLabel, nameList, onOff, updateLabel } from "./labels";
import styles from "./system.module.css";

function FactPanel({ title, items }: { title: string; items: Fact[] }) {
  return (
    <Panel>
      <PanelHead title={title} />
      <Facts items={items} />
    </Panel>
  );
}

interface SystemFactsProps {
  overview: SystemOverview;
  tunnel: TunnelSettings;
  update: UpdateStatus;
  backups: BackupStatus;
}

export function SystemFacts({ overview, tunnel, update, backups }: SystemFactsProps) {
  const { runtime, certificates, counts, security, health } = overview;
  const database = health.readyz.find((item) => item.name === "database");
  const answering = health.services.filter((item) => item.level === "ok").length;
  const nodes = counts.nodes_online + counts.nodes_offline;
  return (
    <div className={styles.columns}>
      <div>
        <FactPanel
          title="Version"
          items={[
            ["Installed", runtime.version],
            [
              "Update",
              update.update_available && update.release_url ? (
                <ExternalButton key="update" variant="link" href={update.release_url}>
                  {updateLabel(update)}
                </ExternalButton>
              ) : (
                updateLabel(update)
              )
            ],
            ["Runs as", update.install_method === "docker" ? "Docker container" : "Program"]
          ]}
        />
        <FactPanel
          title="State"
          items={[
            [
              "Database",
              database && database.level !== "ok" ? (
                <Status key="state" tone="bad">
                  {database.summary}
                </Status>
              ) : (
                "Answers"
              )
            ],
            ["Nodes online", `${counts.nodes_online} of ${nodes}`],
            ["Services answering", `${answering} of ${counts.services}`],
            ["Users", counts.users],
            ["Failed sign-ins", `${counts.auth_failures_24h} in the last 24 hours`],
            ["Admins without second factor", security.admins_without_mfa]
          ]}
        />
        <BackupPanel backups={backups} />
        <SetupPanel />
      </div>
      <div>
        <FactPanel
          title="Addresses"
          items={[
            ["Dashboard and API", listenLabel(runtime.http_addr)],
            ["Services, HTTP", listenLabel(runtime.proxy_http_addr)],
            ["Services, HTTPS", listenLabel(runtime.proxy_https_addr)],
            ["Redirect to HTTPS", onOff(runtime.redirect_http_to_https)]
          ]}
        />
        <FactPanel
          title="Certificates"
          items={[
            ["HTTPS", onOff(runtime.tls_enabled)],
            ["Automatic requests", onOff(runtime.acme_enabled)],
            ["Issuers", nameList(certificates.supported_issuers)],
            ["Checked by", nameList(runtime.acme_challenge_types)],
            counts.dns_providers > 0 && ["DNS providers", nameList(certificates.dns_provider_types)]
          ]}
        />
        <FactPanel
          title="Tunnel"
          items={[
            ["State", tunnel.enabled ? (tunnel.configured ? "On" : "On, public endpoint missing") : "Off"],
            ["Public endpoint", tunnel.server_endpoint || "Not set"],
            ["Listens on", tunnel.listen_port ? `UDP port ${tunnel.listen_port}` : "Not set"],
            ["Network", tunnel.cidr || "Not set"],
            ["Own address", tunnel.server_tunnel_ip || "Not set"],
            ["Nodes", `${tunnel.connected_peer_count} of ${tunnel.configured_peer_count} connected`],
            tunnel.server_public_key
              ? ["Public key", <CopyLine key="key" value={tunnel.server_public_key} label="Copy public key" />]
              : null
          ]}
        />
      </div>
    </div>
  );
}
