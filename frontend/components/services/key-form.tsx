"use client";

import { useState } from "react";

import { Checkbox, Choices, Form, TextField } from "@/components/ui/field";
import { TagsField } from "@/components/ui/select";
import { parsePath } from "@/lib/access-rules";
import { readMethods, type ServiceKeyRequest } from "@/lib/service-keys";

export function KeyForm({ id, onSubmit }: { id: string; onSubmit: (payload: ServiceKeyRequest) => void }) {
  const [name, setName] = useState("");
  const [may, setMay] = useState<"everything" | "read">("everything");
  const [paths, setPaths] = useState<string[]>([]);
  const [days, setDays] = useState("");
  const [inAddress, setInAddress] = useState(false);
  const [checked, setChecked] = useState(false);

  const count = Number(days);
  const errors = {
    name: name.trim() ? null : "Enter a name",
    days: days === "" || (Number.isInteger(count) && count >= 1 && count <= 3650) ? null : "Between 1 and 3650 days"
  };

  const submit = () => {
    if (errors.name || errors.days) {
      setChecked(true);
      return;
    }
    onSubmit({
      name: name.trim(),
      paths,
      methods: may === "read" ? readMethods : [],
      in_address: inAddress,
      ...(days === "" ? {} : { expires_in_days: count })
    });
  };

  return (
    <Form id={id} onSubmit={submit}>
      <TextField label="Name" placeholder="Phone of Lena" maxLength={200} value={name} onChange={setName} error={checked && errors.name} />
      <Choices
        label="May"
        value={may}
        onChange={setMay}
        options={[
          { value: "everything", label: "Read and change" },
          { value: "read", label: "Only read" }
        ]}
      />
      <TagsField
        label="On paths"
        placeholder="Any"
        hint="/api includes everything below, * stands for one part"
        values={paths}
        onChange={setPaths}
        parse={parsePath}
      />
      <TextField
        label="Valid for days"
        placeholder="No limit"
        type="number"
        min={1}
        max={3650}
        value={days}
        onChange={setDays}
        error={checked && errors.days}
      />
      <Checkbox checked={inAddress} onChange={setInAddress} label="Also accept it in the address" hint="For feeds and screens that cannot send a header" />
    </Form>
  );
}
