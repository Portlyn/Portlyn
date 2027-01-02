"use client";

import { Combobox } from "@base-ui/react/combobox";
import { Select as BaseSelect } from "@base-ui/react/select";
import { IconCheck, IconSelector, IconX } from "@tabler/icons-react";
import { type ReactNode, useRef, useState } from "react";

import { Field, type FieldProps } from "@/components/ui/field";
import type { TagParseResult } from "@/lib/access-rules";
import { cx } from "@/lib/cx";
import styles from "./field.module.css";

export interface Option {
  value: string;
  label: string;
  icon?: ReactNode;
}

/** `bare` leaves out the visible label, for filters in a panel head. */
export function Select({
  label,
  hint,
  error,
  value,
  onChange,
  options,
  placeholder = "Select",
  clearLabel,
  bare,
  disabled
}: FieldProps & {
  label: string;
  value: string | null;
  onChange: (value: string | null) => void;
  options: Option[];
  placeholder?: string;
  /** Adds a first entry that sets the value to null. */
  clearLabel?: string;
  bare?: boolean;
  disabled?: boolean;
}) {
  const items: Array<Omit<Option, "value"> & { value: string | null }> = clearLabel ? [{ value: null, label: clearLabel }, ...options] : options;
  const control = (ids?: { id: string; describedBy?: string; invalid?: true }) => (
    <BaseSelect.Root items={items} value={value} onValueChange={(next) => onChange(next)} disabled={disabled}>
      <BaseSelect.Trigger
        id={ids?.id}
        className={cx(styles.input, styles.trigger)}
        style={bare ? { width: "auto", minWidth: 130 } : undefined}
        aria-label={bare ? label : undefined}
        aria-describedby={ids?.describedBy}
        aria-invalid={ids?.invalid}
      >
        <BaseSelect.Value placeholder={placeholder} />
        <BaseSelect.Icon>
          <IconSelector />
        </BaseSelect.Icon>
      </BaseSelect.Trigger>
      <BaseSelect.Portal>
        <BaseSelect.Positioner className={styles.layer} sideOffset={4} alignItemWithTrigger={false}>
          <BaseSelect.Popup className={styles.popup}>
            {items.map((item) => (
              <BaseSelect.Item key={item.value ?? ""} value={item.value} className={styles.option}>
                {item.icon}
                <BaseSelect.ItemText className={styles.optionText}>{item.label}</BaseSelect.ItemText>
                <BaseSelect.ItemIndicator>
                  <IconCheck />
                </BaseSelect.ItemIndicator>
              </BaseSelect.Item>
            ))}
          </BaseSelect.Popup>
        </BaseSelect.Positioner>
      </BaseSelect.Portal>
    </BaseSelect.Root>
  );
  if (bare) {
    return control();
  }
  return (
    <Field label={label} hint={hint} error={error}>
      {control}
    </Field>
  );
}

/** Escape in a closed list would remove every choice at once. */
export function keepOnEscape(onChange: (values: string[]) => void) {
  return (next: string[], details: Combobox.Root.ChangeEventDetails) => {
    if (details.reason !== "escape-key") onChange(next);
  };
}

/** With `onSearch` the options are what the server found, and `nameOf` labels chosen values that are not among them. */
export function MultiSelect({
  label,
  hint,
  error,
  values,
  onChange,
  options,
  placeholder,
  onSearch,
  nameOf,
  empty = "Nothing found"
}: FieldProps & {
  label: string;
  values: string[];
  onChange: (values: string[]) => void;
  options: Option[];
  placeholder: string;
  onSearch?: (text: string) => void;
  nameOf?: (value: string) => string;
  empty?: string;
}) {
  const labels = new Map(options.map((option) => [option.value, option.label]));
  const name = (value: string) => labels.get(value) ?? nameOf?.(value) ?? value;
  const box = useRef<HTMLDivElement>(null);
  return (
    <Field label={label} hint={hint} error={error}>
      {({ id, describedBy }) => (
        <Combobox.Root
          multiple
          items={options.map((option) => option.value)}
          itemToStringLabel={name}
          value={values}
          onValueChange={keepOnEscape(onChange)}
          onInputValueChange={onSearch}
          filter={onSearch ? null : undefined}
        >
          <Combobox.Chips ref={box} className={styles.box}>
            {values.map((value) => (
              <Combobox.Chip key={value} className={styles.chip} aria-label={name(value)}>
                {name(value)}
                <Combobox.ChipRemove aria-label={`Remove ${name(value)}`}>
                  <IconX />
                </Combobox.ChipRemove>
              </Combobox.Chip>
            ))}
            <Combobox.Input id={id} aria-describedby={describedBy} placeholder={values.length === 0 ? placeholder : ""} />
          </Combobox.Chips>
          <Combobox.Portal>
            <Combobox.Positioner className={styles.layer} anchor={box} sideOffset={4}>
              <Combobox.Popup className={styles.popup}>
                <Combobox.Empty className={styles.none}>{empty}</Combobox.Empty>
                <Combobox.List>
                  {(value: string) => (
                    <Combobox.Item key={value} value={value} className={styles.option}>
                      {name(value)}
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

const SPLIT = /[\s,;]+/;

/** Free text entries such as addresses, checked one by one with `parse`. */
export function TagsField({
  label,
  hint,
  action,
  error: outerError,
  values,
  onChange,
  parse,
  placeholder
}: Omit<FieldProps, "label"> & {
  label: string;
  values: string[];
  onChange: (values: string[]) => void;
  parse: (raw: string) => TagParseResult;
  placeholder: string;
}) {
  const [text, setText] = useState("");
  const [error, setError] = useState<string | null>(null);

  const commit = (raw: string) => {
    const next = [...values];
    for (const part of raw.split(SPLIT).filter(Boolean)) {
      const result = parse(part);
      if ("error" in result) {
        setError(result.error);
        setText(part);
        onChange(next);
        return;
      }
      if (!next.includes(result.value)) {
        next.push(result.value);
      }
    }
    setError(null);
    setText("");
    if (next.length !== values.length) {
      onChange(next);
    }
  };

  return (
    <Field label={label} hint={hint} error={error || outerError} action={action}>
      {({ id, describedBy, invalid }) => (
        <div className={styles.box} data-tags data-invalid={invalid}>
          {values.map((value) => (
            <span key={value} className={cx(styles.chip, styles.mono)}>
              {value}
              <button
                type="button"
                aria-label={`Remove ${value}`}
                onClick={() => onChange(values.filter((item) => item !== value))}
              >
                <IconX />
              </button>
            </span>
          ))}
          <input
            id={id}
            value={text}
            placeholder={values.length === 0 ? placeholder : ""}
            aria-describedby={describedBy}
            aria-invalid={invalid}
            autoComplete="off"
            onChange={(event) => {
              const next = event.currentTarget.value;
              if (SPLIT.test(next.trimStart())) {
                commit(next);
              } else {
                setText(next);
                setError(null);
              }
            }}
            onBlur={() => commit(text)}
            onKeyDown={(event) => {
              if (event.key === "Enter" && text.trim()) {
                event.preventDefault();
                commit(text);
              } else if (event.key === "Backspace" && !text && values.length > 0) {
                onChange(values.slice(0, -1));
              }
            }}
          />
        </div>
      )}
    </Field>
  );
}
