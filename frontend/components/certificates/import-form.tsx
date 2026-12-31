"use client";

import { useState } from "react";

import { Form, TextArea } from "@/components/ui/field";

export interface PemPayload {
  certificate_pem: string;
  private_key_pem: string;
}

export function ImportForm({ id, onSubmit }: { id: string; onSubmit: (payload: PemPayload) => void }) {
  const [certificate, setCertificate] = useState("");
  const [key, setKey] = useState("");
  const [checked, setChecked] = useState(false);
  const errors = {
    certificate: certificate.includes("-----BEGIN CERTIFICATE-----") ? null : "Starts with -----BEGIN CERTIFICATE-----",
    key: /-----BEGIN [A-Z ]*PRIVATE KEY-----/.test(key) ? null : "Starts with -----BEGIN PRIVATE KEY-----"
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
      <TextArea
        label="Certificate with its chain (PEM)"
        rows={9}
        mono
        spellCheck={false}
        value={certificate}
        onChange={setCertificate}
        error={checked && errors.certificate}
      />
      <TextArea
        label="Private key (PEM)"
        rows={7}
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
