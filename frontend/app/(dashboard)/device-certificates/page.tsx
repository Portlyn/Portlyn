"use client";

import { IconBan, IconCertificate } from "@tabler/icons-react";

import { AuthoritiesPanel } from "@/components/device-certificates/authorities-panel";
import { CertificateForm, type CertificateRequest } from "@/components/device-certificates/certificate-form";
import { CreatedDialog } from "@/components/device-certificates/created-dialog";
import { AUTHORITIES, type Authority, CERTIFICATES, type DeviceCertificate, type NewDeviceCertificate } from "@/components/device-certificates/device-certificates";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { formatRelative } from "@/lib/format";
import type { User } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";

const FORM = "device-certificate-form";
const SOON = 14 * 24 * 60 * 60 * 1000;

function load() {
  return Promise.all([apiFetch<DeviceCertificate[]>(CERTIFICATES), apiFetch<Authority[]>(AUTHORITIES), apiFetch<User[]>("/api/v1/users")]);
}

function State({ item }: { item: DeviceCertificate }) {
  if (item.status !== "active") return <Status tone="off">{item.status === "revoked" ? "Revoked" : "Expired"}</Status>;
  const soon = Date.parse(item.expires_at) - Date.now() < SOON;
  return <Status tone={soon ? "warn" : "ok"}>Expires {formatRelative(item.expires_at)}</Status>;
}

export default function DeviceCertificatesPage() {
  const { data, error, reload } = useResource(load, "The certificates could not be loaded.");
  const form = useLayer<never>();
  const created = useLayer<NewDeviceCertificate>();
  const revocation = useLayer<DeviceCertificate>();
  const { busy, run } = useAction();
  const [certificates, authorities, users] = data ?? [null, [], []];

  const create = async (payload: CertificateRequest) => {
    const done = await run(async () => {
      const result = await apiFetch<NewDeviceCertificate>(CERTIFICATES, { method: "POST", body: JSON.stringify(payload) });
      form.close();
      created.show(result);
    }, "The certificate could not be created.");
    if (done) await reload();
  };

  const revoke = async () => {
    if (await run(() => apiFetch(`${CERTIFICATES}/${revocation.item?.id}/revoke`, { method: "POST" }), "The certificate could not be revoked.")) {
      revocation.close();
      await reload();
    }
  };

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Device certificates">
          <Button variant="primary" onClick={() => form.show(null)}>
            New certificate
          </Button>
        </PanelHead>
        {certificates ? (
          <DataTable
            items={certificates.toSorted((a, b) => Number(b.status === "active") - Number(a.status === "active"))}
            rowKey={(item) => item.id}
            main={(item) => ({
              title: item.name,
              sub: item.user_email,
              icon: (
                <IconTile>
                  <IconCertificate />
                </IconTile>
              )
            })}
            columns={[
              {
                key: "used",
                label: "Last used",
                width: "minmax(0, 1fr)",
                show: "tablet",
                render: (item) => <span className="muted">{formatRelative(item.last_used_at)}</span>
              },
              { key: "state", label: "Status", width: "minmax(140px, 1fr)", render: (item) => <State item={item} /> }
            ]}
            actions={(item) =>
              item.status === "revoked" ? (
                <span />
              ) : (
                <RowMenu
                  label={`Actions for ${item.name}`}
                  entries={[{ label: "Revoke", icon: <IconBan />, danger: true, onSelect: () => revocation.show(item) }]}
                />
              )
            }
            empty="Phones and computers with a certificate can open services without a password."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>
      {data ? <AuthoritiesPanel items={authorities} onChanged={reload} /> : null}

      <Drawer
        open={form.open}
        onClose={form.close}
        title="New certificate"
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel="Create" />}
      >
        <CertificateForm id={FORM} users={users} onSubmit={(payload) => void create(payload)} />
      </Drawer>
      <CreatedDialog open={created.open} item={created.item} onClose={created.close} />
      <ConfirmDialog
        open={revocation.open}
        onClose={revocation.close}
        onConfirm={() => void revoke()}
        title={`Revoke ${revocation.item?.name}?`}
        confirmLabel="Revoke"
        busy={busy}
      >
        <p>The device loses access at once.</p>
      </ConfirmDialog>
    </PageStack>
  );
}
