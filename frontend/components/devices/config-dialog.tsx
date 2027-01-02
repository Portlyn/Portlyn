"use client";

import QRCode from "qrcode";
import { useEffect, useState } from "react";

import { configFileName, downloadText } from "@/components/devices/config-file";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Form } from "@/components/ui/field";
import { CopyLine, Notice } from "@/components/ui/notice";
import { useT } from "@/lib/language";
import styles from "./config-dialog.module.css";

export interface DeviceConfig {
  name: string;
  config_text: string;
}

export function ConfigDialog({ open, config, onClose }: { open: boolean; config: DeviceConfig | null; onClose: () => void }) {
  const t = useT();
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
      title={t("device.config", { name: config?.name ?? "" })}
      footer={
        <>
          <Button onClick={() => config && downloadText(configFileName(config.name), config.config_text)}>{t("action.download")}</Button>
          <Button variant="primary" onClick={onClose}>
            {t("action.done")}
          </Button>
        </>
      }
    >
      {text ? (
        <Form>
          <Notice tone="warn">{t("device.configOnce")}</Notice>
          {code ? <img className={styles.code} src={code} alt={t("device.qrCode")} /> : null}
          <CopyLine value={text} label={t("device.copyConfig")} />
        </Form>
      ) : null}
    </Dialog>
  );
}
