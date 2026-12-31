"use client";

import { Button } from "@/components/ui/button";
import { CopyLine } from "@/components/ui/notice";
import { Select } from "@/components/ui/select";
import { DataTable } from "@/components/ui/table";
import { formatRelative } from "@/lib/format";
import { endOf, endText, type JoinEnd, joinEnds, type JoinGuest, type JoinLink } from "@/lib/join";
import styles from "./ports.module.css";

/** Who joined by a link, and until when it is open. */
export function JoinDetails({
  link,
  busy,
  onEnd,
  onAllow
}: {
  link: JoinLink;
  busy: boolean;
  onEnd: (expiresAt: string | null) => void;
  onAllow: (guest: JoinGuest, allowed: boolean) => void;
}) {
  return (
    <div className={styles.stack}>
      {link.url ? <CopyLine value={link.url} label="Copy link" /> : null}
      <Select
        label="Open until"
        value="now"
        options={[{ value: "now", label: endText(link) }, ...joinEnds]}
        disabled={busy}
        onChange={(value) => {
          if (value && value !== "now") onEnd(endOf(value as JoinEnd));
        }}
      />
      <DataTable
        items={link.guests}
        rowKey={(guest) => guest.id}
        mainLabel="Friends"
        main={(guest) => ({ title: guest.name, sub: guest.addresses.join(", ") || "Address not known" })}
        columns={[
          {
            key: "joined",
            label: "Joined",
            width: "110px",
            show: "tablet",
            render: (guest) => formatRelative(guest.joined_at)
          },
          {
            key: "allowed",
            label: "",
            width: "118px",
            align: "end",
            render: (guest) => (
              <Button disabled={busy} onClick={() => onAllow(guest, !guest.allowed)}>
                {guest.allowed ? "Remove" : "Let in again"}
              </Button>
            )
          }
        ]}
        empty="Nobody joined yet."
      />
    </div>
  );
}
