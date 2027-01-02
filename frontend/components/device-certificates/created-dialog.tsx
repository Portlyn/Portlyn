"use client";

import QRCode from "qrcode";
import { useEffect, useState } from "react";

import codeStyles from "@/components/devices/config-dialog.module.css";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Form } from "@/components/ui/field";
import { CopyLine, Notice } from "@/components/ui/notice";
import { saveFile } from "@/lib/api";
import { fileFrom, type NewDeviceCertificate, phoneLink } from "./device-certificates";

export function CreatedDialog({ open, item, onClose }: { open: boolean; item: NewDeviceCertificate | null; onClose: () => void }) {
  const [code, setCode] = useState<string | null>(null);
  const link = item && phoneLink(item.file_url);

  useEffect(() => {
    setCode(null);
    if (!link) return;
    let current = true;
    QRCode.toDataURL(link, { margin: 2, width: 480 })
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
      title={`Certificate for ${item?.name}`}
      footer={
        <>
          <Button onClick={() => item && saveFile(`${item.name}.p12`, fileFrom(item.file))}>Download</Button>
          <Button variant="primary" onClick={onClose}>
            Done
          </Button>
        </>
      }
    >
      {item ? (
        <Form>
          <Notice tone="warn">The password is shown only once.</Notice>
          <CopyLine value={item.password} label="Copy password" />
          {link ? (
            <>
              <p>Scan with the phone within an hour. An iPhone finishes in Settings, under Profile Downloaded.</p>
              {code ? <img className={codeStyles.code} src={code} alt="QR code with the link to the certificate" /> : null}
              <CopyLine value={link} label="Copy link" />
            </>
          ) : null}
        </Form>
      ) : null}
    </Dialog>
  );
}
