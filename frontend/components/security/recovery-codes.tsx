"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import styles from "./security.module.css";

function download(text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: "text/plain" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = "portlyn-recovery-codes.txt";
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function RecoveryCodes({ codes }: { codes: string[] }) {
  const [copied, setCopied] = useState(false);
  const text = `${codes.join("\n")}\n`;
  return (
    <div className={styles.setup}>
      <ul className={styles.codes} aria-label="Recovery codes">
        {codes.map((code) => (
          <li key={code}>{code}</li>
        ))}
      </ul>
      <div className={styles.buttons}>
        <Button onClick={() => download(text)}>Download</Button>
        {typeof navigator !== "undefined" && navigator.clipboard ? (
          <Button onClick={() => void navigator.clipboard.writeText(text).then(() => setCopied(true))}>
            {copied ? "Copied" : "Copy"}
          </Button>
        ) : null}
      </div>
    </div>
  );
}
