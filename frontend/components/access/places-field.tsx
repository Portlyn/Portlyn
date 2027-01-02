"use client";

import { Combobox } from "@base-ui/react/combobox";
import { IconCheck, IconX } from "@tabler/icons-react";
import { useRef, useState } from "react";

import { useFoundOperators } from "@/components/access/operator-field";
import type { KnownPlaces } from "@/components/access/use-known-places";
import { useSettled } from "@/components/logs/use-settled";
import { Field, type FieldProps } from "@/components/ui/field";
import fieldStyles from "@/components/ui/field.module.css";
import { keepOnEscape, type Option } from "@/components/ui/select";
import { parseSource } from "@/lib/access-rules";
import { countryOptions } from "@/lib/countries";
import { operatorName } from "@/lib/limits";
import { placeName } from "@/lib/places";

const SPLIT = /[\s,;]+/;

function parseAddress(raw: string) {
  const parsed = raw.trim().startsWith("!") ? null : parseSource(raw);
  return parsed && "value" in parsed ? parsed.value : null;
}

/** Several addresses, typed or pasted with something between them. */
function parseList(text: string) {
  const parts = text.split(SPLIT).filter(Boolean);
  const parsed = parts.map(parseAddress).filter((value) => value !== null);
  return SPLIT.test(text.trimStart()) && parts.length > 0 && parsed.length === parts.length ? parsed : null;
}

/** Named networks to choose from and addresses to type, with `everywhere` also countries and network operators. */
export function PlacesField({
  label,
  hint,
  action,
  placeholder,
  values,
  onChange,
  known,
  everywhere
}: Omit<FieldProps, "error" | "label"> & {
  label: string;
  placeholder: string;
  values: string[];
  onChange: (values: string[]) => void;
  known: KnownPlaces;
  everywhere?: boolean;
}) {
  const [text, setText] = useState("");
  const [error, setError] = useState<string | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const query = text.trim();
  const operators = useFoundOperators(useSettled(everywhere ? query : "", 200));
  const found = new Map(operators.map((item) => [item.asn, item.name]));
  const names = { networks: known.names.networks, operators: new Map([...known.names.operators, ...found]) };
  const name = (value: string) => placeName(value, names);

  const address = parseAddress(query);
  const matches = (option: Option) => option.label.toLowerCase().includes(query.toLowerCase());
  const options: Option[] = [
    ...(address ? [{ value: address, label: address }] : []),
    ...known.networks.map((network) => ({ value: `network:${network.id}`, label: network.name })).filter(matches),
    ...(everywhere ? countryOptions.map((country) => ({ ...country, value: `country:${country.value}` })).filter(matches) : []),
    ...(query ? operators.map((item) => ({ value: `as:${item.asn}`, label: operatorName(item.asn, item.name) })) : [])
  ];
  const labels = new Map(options.map((option) => [option.value, option.label]));

  const add = (more: string[]) => {
    setText("");
    setError(null);
    onChange([...new Set([...values, ...more])]);
  };
  const type = (next: string) => {
    const list = parseList(next);
    if (list) {
      add(list);
      return;
    }
    setText(next);
    setError(null);
  };
  const settle = () => {
    if (address) {
      add([address]);
    } else if (query) {
      setError(everywhere ? `Choose from the list or enter an address, ${query} is neither` : `${query} is not an address or a named network`);
    }
  };

  return (
    <Field label={label} hint={hint} error={error} action={action}>
      {({ id, describedBy, invalid }) => (
        <Combobox.Root
          multiple
          autoHighlight
          items={options.map((option) => option.value)}
          itemToStringLabel={name}
          value={values}
          onValueChange={keepOnEscape((next) => {
            setError(null);
            setText("");
            onChange(next);
          })}
          inputValue={text}
          onInputValueChange={(next, { reason }) => {
            // A click next to the list would empty the field before it settles.
            if (reason === "input-change") type(next);
          }}
          filter={null}
        >
          <Combobox.Chips ref={box} className={fieldStyles.box} data-tags data-invalid={invalid}>
            {values.map((value) => (
              <Combobox.Chip key={value} className={fieldStyles.chip} aria-label={name(value)}>
                {name(value)}
                <Combobox.ChipRemove aria-label={`Remove ${name(value)}`}>
                  <IconX />
                </Combobox.ChipRemove>
              </Combobox.Chip>
            ))}
            <Combobox.Input
              id={id}
              aria-describedby={describedBy}
              aria-invalid={invalid}
              placeholder={values.length === 0 ? placeholder : ""}
              onBlur={settle}
              onKeyDown={(event) => {
                if (event.key === "Enter" && query && options.length === 0) {
                  event.preventDefault();
                  settle();
                }
              }}
            />
          </Combobox.Chips>
          <Combobox.Portal>
            <Combobox.Positioner className={fieldStyles.layer} anchor={box} sideOffset={4}>
              <Combobox.Popup className={fieldStyles.popup}>
                <Combobox.Empty className={fieldStyles.none}>{query ? "Nothing found" : "Enter an address, such as 192.168.1.0/24"}</Combobox.Empty>
                <Combobox.List>
                  {(value: string) => (
                    <Combobox.Item key={value} value={value} className={fieldStyles.option}>
                      {labels.get(value) ?? name(value)}
                      <Combobox.ItemIndicator>
                        <IconCheck />
                      </Combobox.ItemIndicator>
                    </Combobox.Item>
                  )}
                </Combobox.List>
              </Combobox.Popup>
            </Combobox.Positioner>
          </Combobox.Portal>
        </Combobox.Root>
      )}
    </Field>
  );
}
