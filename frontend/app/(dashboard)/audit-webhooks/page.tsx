"use client";

import { IconKey, IconPencil, IconPlayerPause, IconPlayerPlay, IconSend, IconTrash, IconWebhook } from "@tabler/icons-react";

import { AlertEmails } from "@/components/audit-webhooks/alert-emails";
import styles from "@/components/audit-webhooks/audit-webhooks.module.css";
import { DeliveryCell, DeliveryFacts } from "@/components/audit-webhooks/delivery";
import { WebhookForm, type WebhookPayload } from "@/components/audit-webhooks/webhook-form";
import { eventSummary, formatLabels, parseURL } from "@/components/audit-webhooks/webhooks";
import { useLayer } from "@/lib/use-layer";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Dialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { CopyLine, LoadError, Notice } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import type { AuditWebhook } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const FORM = "webhook-form";
const API = "/api/v1/audit-webhooks";

interface TestResult {
  ok: boolean;
  status: number;
  error?: string;
}

const columns: Column<AuditWebhook>[] = [
  {
    key: "events",
    label: "Events",
    width: "minmax(0, 1.2fr)",
    show: "tablet",
    render: (item) => eventSummary(item.event_types ?? [])
  },
  { key: "delivery", label: "Last delivery", width: "minmax(150px, 1fr)", render: (item) => <DeliveryCell item={item} /> }
];

export default function AuditWebhooksPage() {
  const { data: items, error, reload } = useResource(
    () => apiFetch<AuditWebhook[]>(API),
    "The webhooks could not be loaded.",
    15_000
  );
  const form = useLayer<AuditWebhook>();
  const deletion = useLayer<AuditWebhook>();
  const rotation = useLayer<AuditWebhook>();
  const secret = useLayer<{ name: string; value: string }>();
  const test = useLayer<{ name: string; result: TestResult }>();
  const { busy, run } = useAction();

  const patch = (id: number, changes: Partial<WebhookPayload>) =>
    apiFetch<AuditWebhook>(`${API}/${id}`, { method: "PATCH", body: JSON.stringify(changes) });

  const save = async (payload: WebhookPayload) => {
    const saved = await run(async () => {
      if (form.item) {
        await patch(form.item.id, payload);
        form.close();
        return;
      }
      const created = await apiFetch<{ webhook: AuditWebhook; secret: string }>(API, {
        method: "POST",
        body: JSON.stringify(payload)
      });
      form.close();
      secret.show({ name: created.webhook.name, value: created.secret });
    }, "The webhook could not be saved.");
    if (saved) {
      await reload();
    }
  };

  const toggle = async (item: AuditWebhook) => {
    await run(() => patch(item.id, { active: !item.active }), "The webhook could not be changed.");
    await reload();
  };

  const send = async (item: AuditWebhook) => {
    await run(async () => {
      const result = await apiFetch<TestResult>(`${API}/${item.id}/test`, { method: "POST" });
      test.show({ name: item.name, result });
    }, "The test could not be sent.");
  };

  const rotate = async () => {
    const { item } = rotation;
    if (!item) return;
    const done = await run(async () => {
      const result = await apiFetch<{ secret: string }>(`${API}/${item.id}/rotate-secret`, { method: "POST" });
      rotation.close();
      secret.show({ name: item.name, value: result.secret });
    }, "The secret could not be replaced.");
    if (done) {
      await reload();
    }
  };

  const remove = async () => {
    if (await run(() => apiFetch(`${API}/${deletion.item?.id}`, { method: "DELETE" }), "The webhook could not be deleted.")) {
      deletion.close();
      await reload();
    }
  };

  return (
    <PageStack>
      <AlertEmails />
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Webhooks">
          <Button variant="primary" onClick={() => form.show(null)}>
            New webhook
          </Button>
        </PanelHead>
        {items ? (
          <DataTable
            section="webhooks"
            items={items}
            rowKey={(item) => item.id}
            main={(item) => ({
              title: item.name,
              sub: `${formatLabels[item.format] ?? item.format} to ${parseURL(item.url)?.host ?? item.url}`,
              icon: (
                <IconTile>
                  <IconWebhook />
                </IconTile>
              ),
              onClick: () => form.show(item)
            })}
            columns={columns}
            actions={(item) => (
              <RowMenu
                label={`Actions for ${item.name}`}
                entries={[
                  { label: "Edit", icon: <IconPencil />, onSelect: () => form.show(item) },
                  { label: "Send test", icon: <IconSend />, disabled: busy, onSelect: () => void send(item) },
                  { label: "Replace secret", icon: <IconKey />, onSelect: () => rotation.show(item) },
                  {
                    label: item.active ? "Pause" : "Resume",
                    icon: item.active ? <IconPlayerPause /> : <IconPlayerPlay />,
                    onSelect: () => void toggle(item)
                  },
                  "line",
                  { label: "Delete", icon: <IconTrash />, danger: true, onSelect: () => deletion.show(item) }
                ]}
              />
            )}
            empty="Tells Discord, Slack, ntfy or your own program."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>

      <Drawer
        source={{ section: "webhooks", id: form.item?.id }}
        open={form.open}
        onClose={form.close}
        title={form.item?.name ?? "New webhook"}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel={form.item ? "Save" : "Create"} />}
      >
        <WebhookForm key={form.item?.id ?? "new"} id={FORM} item={form.item} onSubmit={(payload) => void save(payload)} />
        {form.item ? <DeliveryFacts item={form.item} /> : null}
      </Drawer>

      <Dialog
        sticky
        open={secret.open}
        onClose={secret.close}
        title={`Secret for ${secret.item?.name}`}
        footer={
          <Button variant="primary" onClick={secret.close}>
            Done
          </Button>
        }
      >
        <div className={styles.result}>
          <p>Copy it now, it is not shown again. The receiver checks the header X-Portlyn-Signature with it.</p>
          <CopyLine value={secret.item?.value ?? ""} label="Copy secret" />
        </div>
      </Dialog>

      <Dialog open={test.open} onClose={test.close} title={`Test of ${test.item?.name}`} footer={<Button onClick={test.close}>Close</Button>}>
        {test.item?.result.ok ? (
          <Status tone="ok">Delivered, the receiver answered with HTTP {test.item.result.status}</Status>
        ) : test.item?.result.status ? (
          <Notice>The receiver answered with HTTP {test.item.result.status}.</Notice>
        ) : (
          <Notice>{test.item?.result.error || "The receiver did not answer."}</Notice>
        )}
      </Dialog>

      <ConfirmDialog
        open={rotation.open}
        onClose={rotation.close}
        onConfirm={() => void rotate()}
        title={`Replace the secret of ${rotation.item?.name}?`}
        confirmLabel="Replace"
        busy={busy}
      >
        <p>The old secret stops working at once.</p>
      </ConfirmDialog>
      <ConfirmDialog
        open={deletion.open}
        onClose={deletion.close}
        onConfirm={() => void remove()}
        title={`Delete ${deletion.item?.name}?`}
        busy={busy}
      />
    </PageStack>
  );
}
