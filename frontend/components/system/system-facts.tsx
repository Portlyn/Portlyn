import { ExternalButton } from "@/components/ui/button";
import { CopyLine } from "@/components/ui/notice";
import { type Fact, Facts, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { formatDateTime } from "@/lib/format";
import type { BackupStatus, SystemOverview, TunnelSettings, UpdateStatus } from "@/lib/types";
import { SetupPanel } from "@/components/setup-file/setup-panel";
import { BackupPanel } from "./backup-panel";
import { durationLabel, listenLabel, nameList, onOff, updateLabel, yesNo } from "./labels";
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
        <BackupPanel backups={backups} />
        <SetupPanel />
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
        <FactPanel
          title="Database"
          items={[
            [
              "State",
              database && database.level !== "ok" ? (
                <Status key="state" tone="bad">
                  {database.summary}
                </Status>
              ) : (
                "Answers"
              )
            ],
            ["Checked", formatDateTime(database?.checked_at ?? overview.checked_at)]
          ]}
        />
      </div>
      <div>
        <FactPanel
          title="Certificates"
          items={[
            ["HTTPS", onOff(runtime.tls_enabled)],
            ["Automatic requests", onOff(runtime.acme_enabled)],
            ["Issuers", nameList(certificates.supported_issuers)],
            ["Checked by", nameList(runtime.acme_challenge_types)],
            ["DNS providers", `${counts.dns_providers}${counts.dns_providers > 0 ? `, ${nameList(certificates.dns_provider_types)}` : ""}`],
            ["Wildcards", certificates.supports_wildcard ? "Possible" : "Not possible"],
            ["Several names", certificates.supports_multi_san ? "Possible" : "Not possible"]
          ]}
        />
        <FactPanel
          title="Cluster"
          items={[
            ["Nodes online", `${counts.nodes_online} of ${nodes}`],
            ["Nodes sign in with", nameList([security.node_heartbeat_auth_mode])],
            ["Services answering", `${answering} of ${counts.services}`],
            ["Routes in the proxy", counts.proxy_routes],
            ["Domains", counts.domains],
            ["Certificates", counts.certificates],
            ["Service groups", counts.service_groups]
          ]}
        />
        <FactPanel
          title="Accounts"
          items={[
            ["Users", counts.users],
            ["Groups", counts.groups],
            ["Failed sign-ins", `${counts.auth_failures_24h} in the last 24 hours`],
            ["Admins without second factor", security.admins_without_mfa],
            ["Second factor for admins", security.require_mfa_for_admins ? "Required" : "Optional"],
            ["Access token", `Valid for ${durationLabel(security.jwt_ttl_seconds)}`],
            ["Session", `Valid for ${durationLabel(security.refresh_token_ttl_seconds)}`],
            ["Secure cookies", yesNo(security.cookie_secure)]
          ]}
        />
      </div>
    </div>
  );
}
