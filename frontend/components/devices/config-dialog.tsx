"use client";

import QRCode from "qrcode";
import { useEffect, useState } from "react";

import { configFileName, downloadText } from "@/components/devices/config-file";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Form } from "@/components/ui/field";
import { CopyLine, Notice } from "@/components/ui/notice";
import type { MeshClientConfigResponse } from "@/lib/types";
import styles from "./config-dialog.module.css";

export function ConfigDialog({ open, config, onClose }: { open: boolean; config: MeshClientConfigResponse | null; onClose: () => void }) {
  const [code, setCode] = useState<string | null>(null);
  const text = config?.config_text;

  useEffect(() => {
    setCode(null);
    if (!text) return;
    let current = true;
    QRCode.toDataURL(text, { margin: 2, width: 480 })
      .then((url) => current && setCode(url))
      .catch(() => undefined);
    return () => {
      current = false;
    };
  }, [text]);

  return (
    <Dialog
        sticky
      open={open}
      onClose={onClose}
      title={`WireGuard config for ${config?.client.name}`}
      footer={
        <>
          <Button onClick={() => config && downloadText(configFileName(config.client.name), config.config_text)}>Download</Button>
          <Button variant="primary" onClick={onClose}>
            Done
          </Button>
        </>
      }
    >
      {text ? (
        <Form>
          <Notice tone="warn">This config is shown only once.</Notice>
          {code ? <img className={styles.code} src={code} alt="QR code for the WireGuard app" /> : null}
          <CopyLine value={text} label="Copy config" />
        </Form>
      ) : null}
    </Dialog>
  );
}
