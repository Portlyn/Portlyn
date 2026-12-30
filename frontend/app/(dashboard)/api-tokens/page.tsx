"use client";

import { IconBan, IconKey } from "@tabler/icons-react";

import styles from "@/components/api-tokens/api-tokens.module.css";
import { TokenForm, type TokenRequest } from "@/components/api-tokens/token-form";
import { useLayer } from "@/components/domains/use-layer";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Dialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { CopyLine, LoadError } from "@/components/ui/notice";
import { PageStack, Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch, buildApiUrl } from "@/lib/api";
import { formatRelative } from "@/lib/format";
import type { ApiToken, ApiTokenCreated } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";

const FORM = "api-token-form";
const API = "/api/v1/api-tokens";
const SOON = 14 * 24 * 60 * 60 * 1000;

function ExpiryCell({ item }: { item: ApiToken }) {
  if (item.status === "revoked") return <Status tone="off">Revoked</Status>;
  if (item.status === "expired") return <Status tone="off">Expired</Status>;
  const text = formatRelative(item.expires_at, "No expiry");
  return item.expires_at && new Date(item.expires_at).getTime() - Date.now() < SOON ? (
    <Status tone="warn">{text}</Status>
  ) : (
    <span className="muted">{text}</span>
  );
}

const columns: Column<ApiToken>[] = [
  {
    key: "role",
    label: "Access",
    width: "minmax(0, 1fr)",
    show: "tablet",
    render: (item) => (item.role === "admin" ? "Full access" : "Read only")
  },
  {
    key: "used",
    label: "Last used",
    width: "minmax(0, 1fr)",
    show: "tablet",
    render: (item) => <span className="muted">{formatRelative(item.last_used_at)}</span>
  },
  { key: "expires", label: "Expires", width: "minmax(120px, 1fr)", render: (item) => <ExpiryCell item={item} /> }
];

function curlExample(token: string) {
  const url = new URL(buildApiUrl("/api/v1/services"), window.location.origin);
  return `curl -H "Authorization: Bearer ${token}" ${url}`;
}

export default function ApiTokensPage() {
  const { data: items, error, reload } = useResource(() => apiFetch<ApiToken[]>(API), "The API tokens could not be loaded.");
  const form = useLayer<never>();
  const created = useLayer<ApiTokenCreated>();
  const revocation = useLayer<ApiToken>();
  const { busy, run } = useAction();
  const sorted = items?.toSorted((a, b) => Number(b.status === "active") - Number(a.status === "active"));

  const create = async (payload: TokenRequest) => {
    const done = await run(async () => {
      const result = await apiFetch<ApiTokenCreated>(API, { method: "POST", body: JSON.stringify(payload) });
      form.close();
      created.show(result);
    }, "The token could not be created.");
    if (done) {
      await reload();
    }
  };

  const revoke = async () => {
    if (await run(() => apiFetch(`${API}/${revocation.item?.id}`, { method: "DELETE" }), "The token could not be revoked.")) {
      revocation.close();
      await reload();
    }
  };

  return (
    <PageStack>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="API tokens">
          <Button variant="primary" onClick={() => form.show(null)}>
            New token
          </Button>
        </PanelHead>
        {sorted ? (
          <DataTable
            items={sorted}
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
            actions={(item) =>
              item.status === "active" ? (
                <RowMenu
                  label={`Actions for ${item.name}`}
                  entries={[{ label: "Revoke", icon: <IconBan />, danger: true, onSelect: () => revocation.show(item) }]}
                />
              ) : (
                <span className={styles.noMenu} />
              )
            }
            empty="Tokens let scripts use the API without a login."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>

      <Drawer
        open={form.open}
        onClose={form.close}
        title="New token"
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel="Create" />}
      >
        <TokenForm id={FORM} onSubmit={(payload) => void create(payload)} />
      </Drawer>

      <Dialog
        open={created.open}
        onClose={created.close}
        title={`Token for ${created.item?.name}`}
        footer={
          <Button variant="primary" onClick={created.close}>
            Done
          </Button>
        }
      >
        {created.item ? (
          <div className={styles.created}>
            <p>Copy it now, it is not shown again.</p>
            <CopyLine value={created.item.token} label="Copy token" />
            <p>Example</p>
            <CopyLine value={curlExample(created.item.token)} label="Copy example" />
          </div>
        ) : null}
      </Dialog>

      <ConfirmDialog
        open={revocation.open}
        onClose={revocation.close}
        onConfirm={() => void revoke()}
        title={`Revoke ${revocation.item?.name}?`}
        confirmLabel="Revoke"
        busy={busy}
      >
        <p>Scripts that use this token lose access at once.</p>
      </ConfirmDialog>
    </PageStack>
  );
}
