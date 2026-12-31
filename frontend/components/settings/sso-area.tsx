import { IconPencil, IconPlayerPause, IconPlayerPlay, IconPlugConnected, IconTrash } from "@tabler/icons-react";
import { useEffect, useState } from "react";

import { ProviderIcon } from "@/components/auth/provider-buttons";
import type { AuthArea } from "@/components/settings/auth-form";
import { PasswordPanel } from "@/components/sign-in-providers/password-panel";
import { presets } from "@/components/sign-in-providers/presets";
import { switched } from "@/components/sign-in-providers/provider-draft";
import { ProviderForm } from "@/components/sign-in-providers/provider-form";
import { TestResult } from "@/components/sign-in-providers/test-result";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Dialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { LoadingRows } from "@/components/ui/empty";
import { RowMenu } from "@/components/ui/menu";
import { LoadError } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { type Column, DataTable } from "@/components/ui/table";
import { ApiError, apiFetch } from "@/lib/api";
import { formatRelative } from "@/lib/format";
import { type SignInProvider, type SignInProviderPayload, type Trip, tripResult, visitProvider } from "@/lib/sign-in-providers";
import type { Group } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import { useResource } from "@/lib/use-resource";

const FORM = "sign-in-provider-form";
const URL = "/api/v1/sign-in-providers";
const PAGE = "/settings?area=sso";

function StateCell({ item }: { item: SignInProvider }) {
  if (!item.enabled) return <Status tone="off">Turned off</Status>;
  if (item.last_test_result === "failed") return <Status tone="bad">Test failed</Status>;
  return <Status tone="ok">On</Status>;
}

function refusalText(err: unknown) {
  if (!(err instanceof ApiError)) return "The hub did not answer.";
  if (err.code === "provider_private_address") return "This address is in a private network. Turn on \"Is in my own network\" if that is right.";
  return err.message.charAt(0).toUpperCase() + err.message.slice(1);
}

const columns: Column<SignInProvider>[] = [
  {
    key: "test",
    label: "Last test",
    width: "minmax(120px, 0.8fr)",
    show: "tablet",
    render: (item) => <span className="muted">{item.last_tested_at ? formatRelative(item.last_tested_at) : "Never"}</span>
  },
  { key: "state", label: "Status", width: "minmax(110px, 0.7fr)", render: (item) => <StateCell item={item} /> }
];

export function SsoArea(area: AuthArea) {
  const { data, error, reload } = useResource(
    () => Promise.all([apiFetch<{ items: SignInProvider[]; redirect_url: string }>(URL), apiFetch<Group[]>("/api/v1/groups")]),
    "The sign-in providers could not be loaded."
  );
  const form = useLayer<SignInProvider>();
  const created = useLayer<SignInProvider>();
  const result = useLayer<Trip>();
  const deletion = useLayer<SignInProvider>();
  const { busy, run } = useAction();
  const [refused, setRefused] = useState<string | null>(null);
  const [list, groups] = data ?? [null, []];
  const items = list?.items;
  const { show: showResult } = result;

  useEffect(() => {
    const trip = tripResult(PAGE);
    if (trip) showResult(trip);
  }, []);

  const edit = (item: SignInProvider | null) => {
    setRefused(null);
    form.show(item);
  };

  const test = (item: SignInProvider) =>
    run(
      () => visitProvider(() => apiFetch(`${URL}/${item.id}/test`, { method: "POST" }), { back: PAGE, provider: item.name, providerId: item.id }),
      `${item.name} could not be opened.`
    );

  const save = async (payload: SignInProviderPayload) => {
    setRefused(null);
    const done = await run(async () => {
      try {
        const saved = await apiFetch<SignInProvider>(form.item ? `${URL}/${form.item.id}` : URL, {
          method: form.item ? "PUT" : "POST",
          body: JSON.stringify(payload)
        });
        form.close();
        if (!form.item) created.show(saved);
      } catch (err) {
        setRefused(refusalText(err));
      }
    }, "");
    if (done) await reload();
  };

  const toggle = async (item: SignInProvider) => {
    await run(() => apiFetch(`${URL}/${item.id}`, { method: "PUT", body: JSON.stringify(switched(item, !item.enabled)) }), "The provider could not be changed.");
    await reload();
  };

  const remove = async () => {
    if (await run(() => apiFetch(`${URL}/${deletion.item?.id}`, { method: "DELETE" }), "The provider could not be deleted.")) {
      deletion.close();
      await reload();
    }
  };

  const tested = items?.find((item) => item.id === result.item?.providerId);
  return (
    <>
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      <Panel>
        <PanelHead title="Single sign-on">
          <Button variant="primary" onClick={() => edit(null)} disabled={!items}>
            New provider
          </Button>
        </PanelHead>
        {items ? (
          <DataTable
            items={items}
            rowKey={(item) => item.id}
            main={(item) => ({
              title: item.name,
              sub: presets[item.kind].label === item.name ? undefined : presets[item.kind].label,
              icon: (
                <IconTile>
                  <ProviderIcon kind={item.kind} />
                </IconTile>
              ),
              onClick: () => edit(item)
            })}
            columns={columns}
            section="sign_in_providers"
            actions={(item) => (
              <RowMenu
                label={`Actions for ${item.name}`}
                entries={[
                  { label: "Edit", icon: <IconPencil />, onSelect: () => edit(item) },
                  { label: "Test sign-in", icon: <IconPlugConnected />, onSelect: () => void test(item) },
                  {
                    label: item.enabled ? "Turn off" : "Turn on",
                    icon: item.enabled ? <IconPlayerPause /> : <IconPlayerPlay />,
                    onSelect: () => void toggle(item)
                  },
                  "line",
                  { label: "Delete", icon: <IconTrash />, danger: true, onSelect: () => deletion.show(item) }
                ]}
              />
            )}
            empty="Sign in with Google, Microsoft, GitHub or your own server."
          />
        ) : error ? null : (
          <LoadingRows />
        )}
      </Panel>
      {items?.some((item) => item.enabled) || area.settings.local_login_disabled ? <PasswordPanel {...area} /> : null}

      <Drawer
        open={form.open}
        onClose={form.close}
        title={form.item?.name ?? "New provider"}
        roomy
        source={{ section: "sign_in_providers", id: form.item?.id }}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel={form.item ? "Save" : "Create"} />}
      >
        <ProviderForm
          key={form.item?.id ?? "new"}
          id={FORM}
          item={form.item}
          groups={groups}
          taken={(items ?? []).filter((item) => item.id !== form.item?.id).map((item) => item.name)}
          redirectURL={form.item?.redirect_url ?? list?.redirect_url ?? ""}
          error={refused}
          onSubmit={(payload) => void save(payload)}
        />
      </Drawer>

      <Dialog
        open={created.open}
        onClose={created.close}
        title={`${created.item?.name} is set up`}
        footer={
          <>
            <Button onClick={created.close}>Close</Button>
            <Button variant="primary" busy={busy} onClick={() => created.item && void test(created.item)}>
              Test sign-in
            </Button>
          </>
        }
      >
        <p>Sign in there once to see what comes back. No account is changed.</p>
      </Dialog>

      <Dialog
        open={result.open}
        onClose={result.close}
        title={`Test of ${result.item?.provider}`}
        footer={
          <>
            <Button onClick={result.close}>Close</Button>
            {tested ? (
              <Button
                variant="primary"
                onClick={() => {
                  result.close();
                  edit(tested);
                }}
              >
                Edit provider
              </Button>
            ) : null}
          </>
        }
      >
        {result.item ? <TestResult trip={result.item} /> : null}
      </Dialog>

      <ConfirmDialog
        open={deletion.open}
        onClose={deletion.close}
        onConfirm={() => void remove()}
        title={`Delete ${deletion.item?.name}?`}
        busy={busy}
      >
        <p>Accounts stay, but nobody can sign in with it any more. Groups that it gave are taken back.</p>
      </ConfirmDialog>
    </>
  );
}
