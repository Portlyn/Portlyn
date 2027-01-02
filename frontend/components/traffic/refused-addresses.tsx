"use client";

import { IconBan, IconUser } from "@tabler/icons-react";
import Link from "next/link";

import { useQuery } from "@/components/logs/use-query";
import { IconTile } from "@/components/ui/app-icon";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { EmptyRow, LoadingRows } from "@/components/ui/empty";
import { LoadError } from "@/components/ui/notice";
import { Panel, PanelHead } from "@/components/ui/panel";
import { toast } from "@/components/ui/toast";
import { ApiError, apiFetch } from "@/lib/api";
import { formatNumber, formatRelative } from "@/lib/format";
import { placeText } from "@/lib/limits";
import { type Period, periodQuery, type RefusedAddress } from "@/lib/traffic";
import { useAction } from "@/lib/use-action";
import { useLayer } from "@/lib/use-layer";
import styles from "./traffic.module.css";

function refusedText(item: RefusedAddress) {
  const times = `${formatNumber(item.count)} ${item.count === 1 ? "time" : "times"}${item.service_name ? ` at ${item.service_name}` : ""}`;
  return [item.device, times, formatRelative(item.last), placeText(item)].filter(Boolean).join(", ");
}

export function RefusedAddresses({ period }: { period: Period }) {
  const { data, error, reload } = useQuery<{ items: RefusedAddress[]; enabled: boolean }>(
    `/api/v1/traffic/refused?${periodQuery(period)}`,
    "The refused addresses could not be loaded."
  );
  const { busy, run } = useAction();
  const question = useLayer<{ address: string; text: string }>();

  const change = async ({ address, blocked }: Pick<RefusedAddress, "address" | "blocked">, own = false) => {
    let asked = false;
    const done = await run(
      () =>
        blocked
          ? apiFetch(`/api/v1/blocked-addresses?address=${encodeURIComponent(address)}`, { method: "DELETE" })
          : apiFetch("/api/v1/blocked-addresses", { method: "POST", body: JSON.stringify({ address, own }) }).catch((err) => {
              if (!(err instanceof ApiError) || err.code !== "own_network") throw err;
              asked = true;
              question.show({ address, text: `${err.message}.` });
            }),
      blocked ? "The address could not be unblocked." : "The address could not be blocked."
    );
    if (asked) return;
    question.close();
    if (done) toast.success(blocked ? `${address} is no longer blocked.` : `${address} is blocked on all domains and ports.`);
    reload();
  };

  return (
    <Panel>
      <PanelHead title="Refused addresses" />
      {error ? <LoadError message={error} onRetry={reload} /> : null}
      {!data && !error ? <LoadingRows /> : null}
      {data?.items.length === 0 ? <EmptyRow>{data.enabled ? "Nobody was refused." : "The request log is turned off."}</EmptyRow> : null}
      {data?.items.map((item) => (
        <div key={item.address} className={styles.item}>
          <IconTile>{item.blocked ? <IconBan /> : <IconUser />}</IconTile>
          <div>
            <Link href={`/access-log?outcome=refused&ip=${encodeURIComponent(item.address)}`}>{item.address}</Link>
            <span>{refusedText(item)}</span>
          </div>
          {item.blocked || !item.in_tunnel ? (
            <Button disabled={busy} onClick={() => void change(item)}>
              {item.blocked ? "Unblock" : item.address.includes("/") ? "Block this network" : "Block this address"}
            </Button>
          ) : null}
        </div>
      ))}
      <ConfirmDialog
        open={question.open}
        onClose={question.close}
        onConfirm={() => void (question.item && change({ address: question.item.address, blocked: false }, true))}
        title={`Block ${question.item?.address}?`}
        confirmLabel="Block"
        busy={busy}
      >
        <p>{question.item?.text}</p>
      </ConfirmDialog>
    </Panel>
  );
}
