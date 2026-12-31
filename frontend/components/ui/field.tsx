"use client";

import { Checkbox as BaseCheckbox } from "@base-ui/react/checkbox";
import { OTPField } from "@base-ui/react/otp-field";
import { Radio } from "@base-ui/react/radio";
import { RadioGroup } from "@base-ui/react/radio-group";
import { Switch as BaseSwitch } from "@base-ui/react/switch";
import { Toggle } from "@base-ui/react/toggle";
import { ToggleGroup } from "@base-ui/react/toggle-group";
import { IconCheck, IconEye, IconEyeOff } from "@tabler/icons-react";
import { type InputHTMLAttributes, type ReactNode, type TextareaHTMLAttributes, useId, useState } from "react";

import { cx } from "@/lib/cx";
import { useT } from "@/lib/language";
import styles from "./field.module.css";

/** Does not submit while a tags field still holds an entry it could not read. */
export function Form({ children, onSubmit, id }: { children: ReactNode; onSubmit?: () => void; id?: string }) {
  return (
    <form
      id={id}
      className={styles.form}
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        const unread = event.currentTarget.querySelector<HTMLInputElement>("[data-tags][data-invalid] input");
        if (unread) {
          unread.focus();
          return;
        }
        onSubmit?.();
      }}
    >
      {children}
    </form>
  );
}

/** Puts two or more fields next to each other where there is room. */
export function FieldRow({ children }: { children: ReactNode }) {
  return <div className={styles.pair}>{children}</div>;
}

export interface FieldProps {
  label: ReactNode;
  /** Only for facts the user needs to fill in the field correctly. */
  hint?: ReactNode;
  error?: ReactNode;
  action?: ReactNode;
}

export function Field({
  label,
  hint,
  error,
  action,
  children
}: FieldProps & { children: (ids: { id: string; describedBy?: string; invalid?: true }) => ReactNode }) {
  const id = useId();
  const noteId = `${id}-note`;
  return (
    <div className={styles.field}>
      <div className={styles.label}>
        <label htmlFor={id}>{label}</label>
        {action}
      </div>
      {children({ id, describedBy: hint || error ? noteId : undefined, invalid: error ? true : undefined })}
      {error ? (
        <span id={noteId} className={styles.error} role="alert">
          {error}
        </span>
      ) : hint ? (
        <span id={noteId} className={styles.hint}>
          {hint}
        </span>
      ) : null}
    </div>
  );
}

type TextProps = Omit<InputHTMLAttributes<HTMLInputElement>, "value" | "onChange"> &
  FieldProps & { value: string; onChange: (value: string) => void; mono?: boolean; large?: boolean };

export function TextField({ label, hint, error, action, value, onChange, mono, large, ...props }: TextProps) {
  return (
    <Field label={label} hint={hint} error={error} action={action}>
      {({ id, describedBy, invalid }) => (
        <input
          id={id}
          type="text"
          className={cx(styles.input, mono && styles.mono, large && styles.large)}
          value={value}
          onChange={(event) => onChange(event.currentTarget.value)}
          aria-describedby={describedBy}
          aria-invalid={invalid}
          {...props}
        />
      )}
    </Field>
  );
}

export function PasswordField({ label, hint, error, action, value, onChange, large, ...props }: TextProps) {
  const [shown, setShown] = useState(false);
  const t = useT();
  return (
    <Field label={label} hint={hint} error={error} action={action}>
      {({ id, describedBy, invalid }) => (
        <div className={styles.reveal}>
          <input
            id={id}
            className={cx(styles.input, large && styles.large)}
            value={value}
            onChange={(event) => onChange(event.currentTarget.value)}
            aria-describedby={describedBy}
            aria-invalid={invalid}
            {...props}
            type={shown ? "text" : "password"}
          />
          <button type="button" tabIndex={-1} aria-label={t(shown ? "action.hide" : "action.show")} onClick={() => setShown(!shown)}>
            {shown ? <IconEyeOff /> : <IconEye />}
          </button>
        </div>
      )}
    </Field>
  );
}

export function TextArea({
  label,
  hint,
  error,
  value,
  onChange,
  mono,
  ...props
}: Omit<TextareaHTMLAttributes<HTMLTextAreaElement>, "value" | "onChange"> &
  FieldProps & { value: string; onChange: (value: string) => void; mono?: boolean }) {
  return (
    <Field label={label} hint={hint} error={error}>
      {({ id, describedBy, invalid }) => (
        <textarea
          id={id}
          className={cx(styles.input, mono && styles.mono)}
          value={value}
          onChange={(event) => onChange(event.currentTarget.value)}
          aria-describedby={describedBy}
          aria-invalid={invalid}
          {...props}
        />
      )}
    </Field>
  );
}

export function SearchInput({
  value,
  onChange,
  label,
  placeholder
}: {
  value: string;
  onChange: (value: string) => void;
  label?: string;
  placeholder?: string;
}) {
  const t = useT();
  return (
    <input
      type="search"
      className={cx(styles.input, styles.search)}
      value={value}
      onChange={(event) => onChange(event.currentTarget.value)}
      aria-label={label ?? t("action.search")}
      placeholder={placeholder ?? t("action.search")}
    />
  );
}

export function Switch({
  checked,
  onChange,
  label,
  hint,
  hideLabel,
  disabled
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
  label: string;
  hint?: ReactNode;
  hideLabel?: boolean;
  disabled?: boolean;
}) {
  const control = (
    <BaseSwitch.Root
      className={styles.switch}
      checked={checked}
      onCheckedChange={onChange}
      disabled={disabled}
      aria-label={hideLabel ? label : undefined}
    >
      <BaseSwitch.Thumb className={styles.thumb} />
    </BaseSwitch.Root>
  );
  if (hideLabel) {
    return control;
  }
  return (
    <label className={styles.toggle}>
      {control}
      <span>
        {label}
        {hint ? <small>{hint}</small> : null}
      </span>
    </label>
  );
}

export function Checkbox({
  checked,
  onChange,
  label,
  hint,
  disabled
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
  label: ReactNode;
  hint?: ReactNode;
  disabled?: boolean;
}) {
  return (
    <label className={styles.toggle}>
      <BaseCheckbox.Root className={styles.check} checked={checked} onCheckedChange={onChange} disabled={disabled}>
        <BaseCheckbox.Indicator>
          <IconCheck stroke={3} />
        </BaseCheckbox.Indicator>
      </BaseCheckbox.Root>
      <span>
        {label}
        {hint ? <small>{hint}</small> : null}
      </span>
    </label>
  );
}

export interface Choice<V extends string> {
  value: V;
  label: ReactNode;
  hint?: ReactNode;
}

export function Choices<V extends string>({
  label,
  value,
  onChange,
  options
}: {
  label: string;
  value: V;
  onChange: (value: V) => void;
  options: Choice<V>[];
}) {
  return (
    <div className={styles.field}>
      <div className={styles.label} aria-hidden>
        {label}
      </div>
      <RadioGroup className={styles.choices} aria-label={label} value={value} onValueChange={(next) => onChange(next as V)}>
        {options.map((option) => (
          <label key={option.value} className={styles.choice}>
            <Radio.Root className={styles.radio} value={option.value}>
              <Radio.Indicator />
            </Radio.Root>
            <span>
              {option.label}
              {option.hint ? <small>{option.hint}</small> : null}
            </span>
          </label>
        ))}
      </RadioGroup>
    </div>
  );
}

export function Segments<V extends string>({
  label,
  value,
  onChange,
  options
}: {
  label: string;
  value: V;
  onChange: (value: V) => void;
  options: Array<{ value: V; label: ReactNode }>;
}) {
  return (
    <ToggleGroup
      className={styles.segments}
      aria-label={label}
      value={[value]}
      onValueChange={(next) => {
        if (next[0]) {
          onChange(next[0] as V);
        }
      }}
    >
      {options.map((option) => (
        <Toggle key={option.value} value={option.value}>
          {option.label}
        </Toggle>
      ))}
    </ToggleGroup>
  );
}

export function CodeInput({
  length,
  value,
  onChange,
  onComplete,
  label,
  letters,
  autoFocus
}: {
  length: number;
  value: string;
  onChange: (value: string) => void;
  onComplete?: (value: string) => void;
  label: string;
  letters?: boolean;
  autoFocus?: boolean;
}) {
  const t = useT();
  return (
    <OTPField.Root
      className={styles.code}
      length={length}
      value={value}
      onValueChange={(next) => onChange(letters ? next.toUpperCase() : next)}
      onValueComplete={(next) => onComplete?.(letters ? next.toUpperCase() : next)}
      validationType={letters ? "alphanumeric" : "numeric"}
      aria-label={label}
    >
      {Array.from({ length }, (_, index) => (
        <OTPField.Input
          key={index}
          aria-label={t("code.character", { label, index: index + 1, length })}
          autoFocus={autoFocus && index === 0}
        />
      ))}
    </OTPField.Root>
  );
}
