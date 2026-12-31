"use client";

import { IconUpload } from "@tabler/icons-react";
import { useRef, useState } from "react";

import styles from "@/components/certificates/certificates.module.css";
import { type PemPayload, splitPem } from "@/components/certificates/pem";
import { Button } from "@/components/ui/button";
import { Form, TextArea } from "@/components/ui/field";

export function AuthorityForm({ id, onSubmit }: { id: string; onSubmit: (payload: PemPayload) => void }) {
  const [certificate, setCertificate] = useState("");
  const [key, setKey] = useState("");
  const [checked, setChecked] = useState(false);
  const picker = useRef<HTMLInputElement>(null);
  const error = certificate.includes("-----BEGIN CERTIFICATE-----") ? null : "Starts with -----BEGIN CERTIFICATE-----";

  const read = async (files: FileList | null) => {
    if (!files?.length) return;
    const texts = await Promise.all([...files].map((file) => file.text()));
    const found = splitPem(texts.join("\n"));
    if (found.certificate_pem) setCertificate(found.certificate_pem);
    if (found.private_key_pem) setKey(found.private_key_pem);
    setChecked(true);
  };

  return (
    <Form id={id} onSubmit={() => (error ? setChecked(true) : onSubmit({ certificate_pem: certificate, private_key_pem: key }))}>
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
      </div>
      <TextArea
        label="Certificate of the authority (PEM)"
        rows={8}
        mono
        spellCheck={false}
        value={certificate}
        onChange={setCertificate}
        error={checked && error}
      />
      <TextArea
        label="Private key (PEM)"
        hint="Only if Portlyn should make certificates with it"
        rows={6}
        mono
        spellCheck={false}
        autoComplete="off"
        value={key}
        onChange={setKey}
      />
    </Form>
  );
}
