"use client";

import { useState } from "react";

import { Form, TextField } from "@/components/ui/field";
import { Select } from "@/components/ui/select";
import type { Service } from "@/lib/types";

const intervals = [
  { value: "30", label: "30 seconds" },
  { value: "60", label: "1 minute" },
  { value: "300", label: "5 minutes" },
  { value: "900", label: "15 minutes" }
];

export function HealthForm({ id, service, onSubmit }: { id: string; service: Service; onSubmit: (payload: Record<string, unknown>) => void }) {
  const [path, setPath] = useState(service.health_path ?? "");
  const [status, setStatus] = useState(service.health_status ? String(service.health_status) : "");
  const [interval, setInterval] = useState(String(service.health_interval || 30));
  const [checked, setChecked] = useState(false);
  const wrongPath = path.trim() !== "" && !/^\/(?!\/)\S*$/.test(path.trim());
  const wrongStatus = status.trim() !== "" && !/^[1-5]\d\d$/.test(status.trim());
  const options = intervals.some((item) => item.value === interval) ? intervals : [...intervals, { value: interval, label: `${interval} seconds` }];

  const submit = () => {
    if (wrongPath || wrongStatus) {
      setChecked(true);
      return;
    }
    onSubmit({ health_path: path.trim(), health_status: Number(status), health_interval: Number(interval) });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField
        label="Path"
        placeholder="Same as the target"
        value={path}
        onChange={setPath}
        error={checked && wrongPath && "A path like /health"}
        autoCapitalize="none"
        spellCheck={false}
      />
      <TextField
        label="Expected status"
        placeholder="Anything below 500"
        inputMode="numeric"
        value={status}
        onChange={setStatus}
        error={checked && wrongStatus && "100 to 599"}
      />
      <Select label="Check every" value={interval} options={options} onChange={(next) => setInterval(next ?? "30")} />
    </Form>
  );
}
