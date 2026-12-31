"use client";

import { IconUpload } from "@tabler/icons-react";
import { useRef, useState } from "react";

import styles from "@/components/certificates/certificates.module.css";
import { type PemPayload, splitPem } from "@/components/certificates/pem";
import { Button } from "@/components/ui/button";
import { Form, TextArea } from "@/components/ui/field";

/** Files or pasted text, the parts are sorted out by themselves. */
export function ImportForm({ id, onSubmit }: { id: string; onSubmit: (payload: PemPayload) => void }) {
  const [certificate, setCertificate] = useState("");
  const [key, setKey] = useState("");
  const [checked, setChecked] = useState(false);
  const picker = useRef<HTMLInputElement>(null);
  const errors = {
    certificate: certificate.includes("-----BEGIN CERTIFICATE-----") ? null : "Starts with -----BEGIN CERTIFICATE-----",
    key: /-----BEGIN [A-Z ]*PRIVATE KEY-----/.test(key) ? null : "Starts with -----BEGIN PRIVATE KEY-----"
  };

  const read = async (files: FileList | null) => {
    if (!files?.length) return;
    const texts = await Promise.all([...files].map((file) => file.text()));
    const found = splitPem(texts.join("\n"));
    if (found.certificate_pem) setCertificate(found.certificate_pem);
    if (found.private_key_pem) setKey(found.private_key_pem);
    setChecked(true);
  };

  const submit = () => {
    if (errors.certificate || errors.key) {
      setChecked(true);
      return;
    }
    onSubmit({ certificate_pem: certificate, private_key_pem: key });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <div
        className={styles.pick}
        onDragOver={(event) => event.preventDefault()}
        onDrop={(event) => {
          event.preventDefault();
          void read(event.dataTransfer.files);
        }}
      >
        <input ref={picker} type="file" multiple accept=".pem,.crt,.cer,.key,.txt" onChange={(event) => void read(event.currentTarget.files)} />
        <Button onClick={() => picker.current?.click()}>
          <IconUpload />
          Choose files
        </Button>
        Certificate and private key
      </div>
      <TextArea
        label="Certificate with its chain (PEM)"
        rows={8}
        mono
        spellCheck={false}
        value={certificate}
        onChange={setCertificate}
        error={checked && errors.certificate}
      />
      <TextArea
        label="Private key (PEM)"
        rows={6}
        mono
        spellCheck={false}
        autoComplete="off"
        value={key}
        onChange={setKey}
        error={checked && errors.key}
      />
    </Form>
  );
}
