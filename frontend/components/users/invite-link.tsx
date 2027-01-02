"use client";

import QRCode from "qrcode";
import { useEffect, useState } from "react";

import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Form } from "@/components/ui/field";
import { CopyLine, Notice } from "@/components/ui/notice";
import { formatDateTime } from "@/lib/format";
import { type InvitationLink, invitationName } from "@/lib/people";
import styles from "./invite-link.module.css";

export function InviteLink({ open, invitation, onClose }: { open: boolean; invitation: InvitationLink | null; onClose: () => void }) {
  const [code, setCode] = useState<string | null>(null);
  const link = invitation?.link;

  useEffect(() => {
    setCode(null);
    if (!link) return;
    let current = true;
    QRCode.toDataURL(link, { margin: 2, width: 440 })
      .then((url) => current && setCode(url))
      .catch(() => undefined);
    return () => {
      current = false;
    };
  }, [link]);

  return (
    <Dialog
      sticky
      open={open}
      onClose={onClose}
      title={invitation ? `Invitation for ${invitationName(invitation)}` : ""}
      footer={
        <Button variant="primary" onClick={onClose}>
          Done
        </Button>
      }
    >
      {invitation ? (
        <Form>
          {invitation.mail === "sent" ? <Notice tone="plain">Sent to {invitation.email}</Notice> : null}
          {invitation.mail === "failed" ? <Notice>The email could not be sent. Pass the link on yourself.</Notice> : null}
          <Notice tone="warn">This link is shown only once. It works once, until {formatDateTime(invitation.expires_at)}.</Notice>
          {code ? <img className={styles.code} src={code} alt="QR code of the invitation link" /> : null}
          <CopyLine value={invitation.link} label="Copy link" />
        </Form>
      ) : null}
    </Dialog>
  );
}
