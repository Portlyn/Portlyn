"use client";

import { IconBan, IconKey } from "@tabler/icons-react";

import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Dialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { RowMenu } from "@/components/ui/menu";
import { CopyLine, LoadError } from "@/components/ui/notice";
import { Panel, PanelActions, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { appWithRules, letsAppIn, rulesForApp } from "@/lib/app-rules";
import { formatRelative } from "@/lib/format";
import { effectiveSource, inheritedGroup, whoOf } from "@/lib/service-access";
import { serviceHostname } from "@/lib/service-host";
import { keyExamples, keyScope, type ServiceKey, type ServiceKeyCreated, type ServiceKeyRequest } from "@/lib/service-keys";
import type { AccessRule, Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";
import { KeyForm } from "./key-form";
import styles from "./keys.module.css";

const FORM = "service-key-form";

const columns: Column<ServiceKey>[] = [
  { key: "scope", label: "May", width: "minmax(0, 1fr)", show: "tablet", render: keyScope },
  {
    key: "used",
    label: "Last used",
    width: "minmax(0, 0.8fr)",
    show: "tablet",
    render: (item) => <span className="muted">{formatRelative(item.last_used_at)}</span>
  },
  {
    key: "ends",
    label: "Ends",
    width: "100px",
    render: (item) =>
      item.status === "expired" ? <Status tone="off">Ended</Status> : <span className="muted">{formatRelative(item.expires_at, "Never")}</span>
  }
];

function CreatedKey({ service, item }: { service: Service; item: ServiceKeyCreated }) {
  const { header, curl, address } = keyExamples(service, item);
  return (
    <div className={styles.created}>
      <p>Copy it now, it is not shown again.</p>
      <CopyLine value={item.key} label="Copy key" />
      <p>Header</p>
      <CopyLine value={header} label="Copy header" />
      <p>Command</p>
      <CopyLine value={curl} label="Copy command" />
      {address ? (
        <>
          <p>Address</p>
          <CopyLine value={address} label="Copy address" />
        </>
      ) : null}
      <p>Apps that ask for a user name and password take the key as password, with any name.</p>
    </div>
  );
}

export function KeysPanel({ service, onRules, busy }: { service: Service; onRules: (rules: AccessRule[]) => void; busy: boolean }) {
  const api = `/api/v1/services/${service.id}/keys`;
  const { data: items, error, reload } = useResource(() => apiFetch<ServiceKey[]>(api), "The keys could not be loaded.", 30_000);
  const form = useLayer<true>();
  const created = useLayer<ServiceKeyCreated>();
  const opening = useLayer<string>();
  const revocation = useLayer<ServiceKey>();
  const action = useAction();

  const rules = service.access_rules ?? [];
  const allRules = [...rules, ...(inheritedGroup(service)?.access_rules ?? [])];
  const open = whoOf(effectiveSource(service)) === "public";
  if (open && !items?.length && !allRules.some((rule) => rule.action === "authenticate")) return null;

  const app = open ? null : appWithRules(service.name, serviceHostname(service));

  const create = async (payload: ServiceKeyRequest) => {
    const done = await action.run(async () => {
      const result = await apiFetch<ServiceKeyCreated>(api, { method: "POST", body: JSON.stringify(payload) });
      form.close();
      created.show(result);
    }, "The key could not be created.");
    if (done) await reload();
  };

  const revoke = async () => {
    if (await action.run(() => apiFetch(`${api}/${revocation.item?.id}`, { method: "DELETE" }), "The key could not be revoked.")) {
      revocation.close();
      await reload();
    }
  };

  return (
    <Panel>
      <PanelHead title="Keys for apps" note={items?.length === 0 ? "none" : undefined}>
        <PanelActions>
          {app && !letsAppIn(rules, app, service.path) ? (
            <Button busy={busy} onClick={() => opening.show(app)}>
              Let the mobile app in
            </Button>
          ) : null}
          <Button onClick={() => form.show(true)}>New key</Button>
        </PanelActions>
      </PanelHead>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {items?.length ? (
        <DataTable
          items={items}
          rowKey={(item) => item.id}
          main={(item) => ({
            title: item.name,
            sub: `Starts with ${item.prefix}`,
            icon: (
              <IconTile>
                <IconKey />
              </IconTile>
            )
          })}
          columns={columns}
          actions={(item) => (
            <RowMenu
              label={`Actions for ${item.name}`}
              entries={[{ label: "Revoke", icon: <IconBan />, danger: true, onSelect: () => revocation.show(item) }]}
            />
          )}
          empty=""
        />
      ) : null}

      <Drawer
        open={form.open}
        onClose={form.close}
        title="New key"
        footer={<DrawerButtons form={FORM} busy={action.busy} onCancel={form.close} submitLabel="Create" />}
      >
        <KeyForm id={FORM} onSubmit={(payload) => void create(payload)} />
      </Drawer>
      <Dialog
        sticky
        open={created.open}
        onClose={created.close}
        title={`Key for ${created.item?.name}`}
        footer={
          <Button variant="primary" onClick={created.close}>
            Done
          </Button>
        }
      >
        {created.item ? <CreatedKey service={service} item={created.item} /> : null}
      </Dialog>
      <ConfirmDialog
        open={opening.open}
        onClose={opening.close}
        onConfirm={() => {
          if (app) onRules([...rules, ...rulesForApp(app, service.path)]);
          opening.close();
        }}
        title={`Let the ${opening.item} app in?`}
        confirmLabel="Let in"
        busy={busy}
      >
        <p>What the app calls opens without a sign-in here. {opening.item} still asks for its own.</p>
      </ConfirmDialog>
      <ConfirmDialog
        open={revocation.open}
        onClose={revocation.close}
        onConfirm={() => void revoke()}
        title={`Revoke ${revocation.item?.name}?`}
        confirmLabel="Revoke"
        busy={action.busy}
      >
        <p>Apps that use this key lose access at once.</p>
      </ConfirmDialog>
    </Panel>
  );
}
