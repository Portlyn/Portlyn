"use client";

import { IconLogout } from "@tabler/icons-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { LoadError } from "@/components/ui/notice";
import { Panel, PanelFoot, PanelHead } from "@/components/ui/panel";
import { type Column, DataTable } from "@/components/ui/table";
import { apiFetch } from "@/lib/api";
import { formatDateTime, formatRelative } from "@/lib/format";
import { effectiveSource, whoOf } from "@/lib/service-access";
import type { Service } from "@/lib/types";
import { useAction } from "@/lib/use-action";
import { useResource } from "@/lib/use-resource";
import { ShareDialog } from "./share-dialog";
import styles from "./sharing-panels.module.css";
import {
  endText,
  guestsText,
  linkName,
  methodLabels,
  type SharedLink,
  usesText,
  openedText,
  type Visit,
  type VisitEnd,
  visitEnd,
  visitorName,
  visitorPlace
} from "./sharing";

const SHORT = 6;

type Ending = { link: SharedLink } | { visit: Visit };

const visitColumns: Column<Visit>[] = [
  { key: "method", label: "Came with", width: "110px", show: "tablet", render: (visit) => methodLabels[visit.method] },
  {
    key: "first",
    label: "First seen",
    width: "minmax(0, 0.7fr)",
    show: "desktop",
    render: (visit) => <span className="muted">{formatDateTime(visit.first_seen_at)}</span>
  },
  {
    key: "last",
    label: "Last seen",
    width: "minmax(0, 0.6fr)",
    render: (visit) => <span title={formatDateTime(visit.last_seen_at)}>{formatRelative(visit.last_seen_at)}</span>
  }
];

const linkColumns = (onEnd: (link: SharedLink) => void): Column<SharedLink>[] => [
  { key: "uses", label: "Opened", width: "minmax(0, 0.4fr)", show: "tablet", render: usesText },
  {
    key: "last",
    label: "Last use",
    width: "minmax(0, 0.6fr)",
    show: "tablet",
    render: (link) => <span title={formatDateTime(link.last_used_at)}>{formatRelative(link.last_used_at)}</span>
  },
  {
    key: "end",
    label: "",
    width: "90px",
    align: "end",
    render: (link) => (
      <Button aria-label={`End ${linkName(link)} now`} onClick={() => onEnd(link)}>
        End now
      </Button>
    )
  }
];

/** Shared links and who is in, together with the dialog that makes a link. */
export function SharingPanels({ service, open, onClose }: { service: Service; open: boolean; onClose: () => void }) {
  const path = `/api/v1/services/${service.id}`;
  const { data, error, reload } = useResource(
    () => Promise.all([apiFetch<SharedLink[]>(`${path}/links`), apiFetch<Visit[]>(`${path}/visits`)]),
    "The visitors could not be loaded.",
    10_000
  );
  const [all, setAll] = useState(false);
  const [ending, setEnding] = useState<{ open: boolean; item?: Ending }>({ open: false });
  const { busy, run } = useAction();

  const [links, visits] = data ?? [[], []];
  const item = ending.item;
  const guests = item && "link" in item ? visits.filter((visit) => visit.link_id === item.link.id).length : 0;

  const end: VisitEnd | undefined =
    item &&
    ("link" in item
      ? { title: `End ${linkName(item.link)} now?`, text: guestsText(guests), confirm: "End now", path: `${path}/links/${item.link.id}`, method: "DELETE" }
      : visitEnd(item.visit, links, service));

  const confirmed = async () => {
    if (!end) return;
    if (await run(() => apiFetch(end.path, { method: end.method, body: end.body }), "The access could not be ended.")) {
      setEnding({ ...ending, open: false });
      await reload();
    }
  };

  return (
    <>
      {links.length > 0 ? (
        <Panel>
          <PanelHead title="Shared links" />
          <DataTable
            items={links}
            rowKey={(link) => link.id}
            main={(link) => ({
              title: linkName(link),
              sub: (
                <>
                  <span title={formatDateTime(link.expires_at, "")}>{endText(link)}</span>
                  <span className={styles.onPhones}>{openedText(link)}</span>
                </>
              )
            })}
            columns={linkColumns((link) => setEnding({ open: true, item: { link } }))}
            empty=""
          />
        </Panel>
      ) : null}
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {data && (visits.length > 0 || whoOf(effectiveSource(service)) !== "public") ? (
        <Panel>
          <PanelHead title="Who is in" note={visits.length > 0 ? visits.length : undefined} />
          <DataTable
            items={all ? visits : visits.slice(0, SHORT)}
            rowKey={(visit) => visit.id}
            mainLabel="Visitor"
            main={(visit) => ({ title: visitorName(visit, links), sub: visitorPlace(visit) })}
            columns={visitColumns}
            actions={(visit) => (
              <Button
                variant="quiet"
                iconOnly
                title="End"
                aria-label={`End the visit of ${visitorName(visit, links)}, ${visitorPlace(visit)}`}
                onClick={() => setEnding({ open: true, item: { visit } })}
              >
                <IconLogout />
              </Button>
            )}
            empty="Nobody right now."
          />
          {visits.length > SHORT ? (
            <PanelFoot>
              <span>{all ? "" : `${visits.length - SHORT} more`}</span>
              <Button onClick={() => setAll(!all)}>{all ? "Show less" : "Show all"}</Button>
            </PanelFoot>
          ) : null}
        </Panel>
      ) : null}
      <ShareDialog service={service} open={open} onClose={onClose} onShared={() => void reload()} />
      <ConfirmDialog
        open={ending.open}
        onClose={() => setEnding({ ...ending, open: false })}
        onConfirm={() => void confirmed()}
        title={end?.title}
        confirmLabel={end?.confirm}
        busy={busy}
      >
        <p>{end?.text}</p>
      </ConfirmDialog>
    </>
  );
}
