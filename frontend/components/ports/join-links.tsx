"use client";

import { IconLink, IconTrash, IconUsers } from "@tabler/icons-react";
import { useState } from "react";

import { JoinDetails } from "@/components/ports/join-details";
import { JoinForm, type JoinPayload } from "@/components/ports/join-form";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Dialog, Drawer, DrawerButtons } from "@/components/ui/dialog";
import { RowMenu } from "@/components/ui/menu";
import { CopyLine, copyText } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { endText, type JoinLink } from "@/lib/join";
import type { PortForward } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";

const FORM = "join-form";

function friends(link: JoinLink) {
  const count = link.guests.filter((guest) => guest.allowed).length;
  return count === 1 ? "1 friend" : `${count} friends`;
}

export function JoinLinks({
  links,
  ports,
  form,
  reload
}: {
  links: JoinLink[];
  ports: PortForward[];
  /** Opened from the menu of a port as well. */
  form: ReturnType<typeof useLayer<PortForward>>;
  reload: () => Promise<void>;
}) {
  const details = useLayer<number>();
  const removal = useLayer<JoinLink>();
  const [created, setCreated] = useState<JoinLink | null>(null);
  const [showCreated, setShowCreated] = useState(false);
  const { busy, run } = useAction();
  const open = links.find((link) => link.id === details.item);

  const create = async (payload: JoinPayload) => {
    const done = await run(async () => {
      setCreated(await apiFetch<JoinLink>("/api/v1/join-links", { method: "POST", body: JSON.stringify(payload) }));
    }, "The link could not be created.");
    if (done) {
      form.close();
      setShowCreated(true);
      await reload();
    }
  };

  const change = async (path: string, body: unknown, failure: string) => {
    await run(() => apiFetch(`/api/v1/join-links/${path}`, { method: "PATCH", body: JSON.stringify(body) }), failure);
    await reload();
  };

  const remove = async () => {
    if (await run(() => apiFetch(`/api/v1/join-links/${removal.item?.id}`, { method: "DELETE" }), "The link could not be ended.")) {
      removal.close();
      details.close();
      await reload();
    }
  };

  return (
    <>
      <Panel>
        <PanelHead title="Join links">
          <Button onClick={() => form.show(null)}>New link</Button>
        </PanelHead>
        <DataTable
          items={links}
          rowKey={(link) => link.id}
          main={(link) => ({ title: link.name, sub: link.start_page ? `${endText(link)}, from the start page` : endText(link), onClick: () => details.show(link.id) })}
          columns={[
            {
              key: "friends",
              label: "Friends",
              width: "minmax(100px, 1fr)",
              render: (link) => (link.active ? <Status tone="ok">{friends(link)}</Status> : <Status tone="off">Ended</Status>)
            }
          ]}
          actions={(link) => (
            <RowMenu
              label={`Actions for ${link.name}`}
              entries={[
                ...(link.url ? [{ label: "Copy link", icon: <IconLink />, onSelect: () => void copyText(link.url ?? "") }] : []),
                { label: "Friends", icon: <IconUsers />, onSelect: () => details.show(link.id) },
                "line" as const,
                { label: link.active ? "End" : "Delete", icon: <IconTrash />, danger: true, onSelect: () => removal.show(link) }
              ]}
            />
          )}
          empty="Friends open a link and get in, everybody else stays out."
        />
      </Panel>

      <Drawer
        open={form.open}
        onClose={form.close}
        title={form.item ? `Invite to ${form.item.name}` : "New link"}
        footer={<DrawerButtons form={FORM} busy={busy} onCancel={form.close} submitLabel="Create link" />}
      >
        <JoinForm key={form.item?.id ?? "new"} id={FORM} port={form.item} ports={ports} onSubmit={(payload) => void create(payload)} />
      </Drawer>

      <Dialog
        open={showCreated}
        onClose={() => setShowCreated(false)}
        title={created?.name}
        footer={
          <Button variant="primary" onClick={() => setShowCreated(false)}>
            Done
          </Button>
        }
      >
        {created?.url ? <CopyLine value={created.url} label="Copy link" /> : null}
      </Dialog>

      <Drawer
        open={details.open && open !== undefined}
        onClose={details.close}
        title={open?.name ?? ""}
        footer={
          <Button variant="danger" onClick={() => removal.show(open ?? null)}>
            {open?.active ? "End link" : "Delete link"}
          </Button>
        }
      >
        {open ? (
          <JoinDetails
            link={open}
            busy={busy}
            onEnd={(expiresAt) =>
              void change(String(open.id), expiresAt ? { expires_at: expiresAt } : { clear_expires_at: true }, "The link could not be changed.")
            }
            onAllow={(guest, allowed) => void change(`${open.id}/guests/${guest.id}`, { allowed }, "The friend could not be changed.")}
          />
        ) : null}
      </Drawer>

      <ConfirmDialog
        open={removal.open}
        onClose={removal.close}
        onConfirm={() => void remove()}
        title={removal.item?.active ? `End ${removal.item.name}?` : `Delete ${removal.item?.name}?`}
        confirmLabel={removal.item?.active ? "End" : "Delete"}
        busy={busy}
      >
        <p>
          {removal.item?.start_page
            ? "Everybody who joined from the start page is kept out until they join again."
            : "Everybody who joined by this link is kept out."}
        </p>
      </ConfirmDialog>
    </>
  );
}
