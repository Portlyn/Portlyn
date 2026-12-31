"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import { saveFile } from "@/lib/api";
import { useT } from "@/lib/language";
import styles from "./security.module.css";

function download(text: string) {
  saveFile("portlyn-recovery-codes.txt", new Blob([text], { type: "text/plain" }));
}

export function RecoveryCodes({ codes }: { codes: string[] }) {
  const t = useT();
  const [copied, setCopied] = useState(false);
  const text = `${codes.join("\n")}\n`;
  return (
    <div className={styles.setup}>
      <ul className={styles.codes} aria-label={t("recovery.title")}>
        {codes.map((code) => (
          <li key={code}>{code}</li>
        ))}
      </ul>
      <div className={styles.buttons}>
        <Button onClick={() => download(text)}>{t("action.download")}</Button>
        {typeof navigator !== "undefined" && navigator.clipboard ? (
          <Button onClick={() => void navigator.clipboard.writeText(text).then(() => setCopied(true))}>
            {copied ? t("action.copied") : t("action.copy")}
          </Button>
        ) : null}
      </div>
    </div>
  );
}
