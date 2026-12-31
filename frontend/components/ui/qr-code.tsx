"use client";

import QRCode from "qrcode";
import { useEffect, useState } from "react";

import styles from "./qr-code.module.css";

export function QrCode({ value, label }: { value: string; label: string }) {
  const [image, setImage] = useState<string | null>(null);
  useEffect(() => {
    let current = true;
    QRCode.toDataURL(value, { margin: 2, width: 480 })
      .then((url) => current && setImage(url))
      .catch(() => undefined);
    return () => {
      current = false;
    };
  }, [value]);
  return image ? <img className={styles.code} src={image} alt={label} /> : <span className={styles.code} />;
}
