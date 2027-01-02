"use client";

import { useEffect, useState } from "react";

import { useSettled } from "@/components/logs/use-settled";
import { MultiSelect } from "@/components/ui/select";
import { apiFetch } from "@/lib/api";
import { operatorName } from "@/lib/limits";

interface Operator {
  asn: number;
  name: string;
}

const find = (query: string) => apiFetch<{ items: Operator[] }>(`/api/v1/geo/operators?${query}`).then((answer) => answer.items);

/** Names of operators by number. Numbers without a name stay out. */
export function useOperatorNames(numbers: number[]) {
  const [names, setNames] = useState<ReadonlyMap<number, string>>(new Map());
  const missing = numbers.filter((asn) => !names.has(asn)).join(",");
  useEffect(() => {
    if (!missing) return;
    let current = true;
    find(`asn=${missing}`)
      .then((items) => {
        if (current) setNames((known) => new Map([...known, ...items.map((item) => [item.asn, item.name] as const)]));
      })
      .catch(() => undefined);
    return () => {
      current = false;
    };
  }, [missing]);
  return names;
}

/** Operators that the hub finds for a part of the name or a number. */
export function useFoundOperators(query: string) {
  const [found, setFound] = useState<Operator[]>([]);
  useEffect(() => {
    let current = true;
    if (!query) {
      setFound([]);
      return;
    }
    find(`q=${encodeURIComponent(query)}`)
      .then((items) => {
        if (current) setFound(items);
      })
      .catch(() => undefined);
    return () => {
      current = false;
    };
  }, [query]);
  return found;
}

export function OperatorField({
  label,
  placeholder,
  values,
  onChange
}: {
  label: string;
  placeholder: string;
  values: number[];
  onChange: (values: number[]) => void;
}) {
  const [text, setText] = useState("");
  const query = useSettled(text.trim(), 200);
  const found = useFoundOperators(query);
  const names = useOperatorNames(values);

  const nameOf = (asn: number) => operatorName(asn, found.find((item) => item.asn === asn)?.name ?? names.get(asn));
  const shown = query ? found.map((item) => item.asn) : values;
  return (
    <MultiSelect
      label={label}
      placeholder={placeholder}
      empty={query ? "Nothing found" : "Type a name or a number"}
      onSearch={setText}
      nameOf={(value) => nameOf(Number(value))}
      options={shown.map((asn) => ({ value: String(asn), label: nameOf(asn) }))}
      values={values.map(String)}
      onChange={(next) => onChange(next.map(Number))}
    />
  );
}
