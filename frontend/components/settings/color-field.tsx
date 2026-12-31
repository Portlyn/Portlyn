import { Field } from "@/components/ui/field";
import fieldStyles from "@/components/ui/field.module.css";
import styles from "./settings.module.css";

/** The colour picker of the browser only takes six digits. */
function pickerValue(value: string) {
  const short = /^#([0-9a-f])([0-9a-f])([0-9a-f])$/i.exec(value.trim());
  if (short) return `#${short.slice(1).map((part) => part + part).join("")}`;
  return /^#[0-9a-f]{6}$/i.test(value.trim()) ? value.trim() : "#000000";
}

export function isColor(value: string) {
  return typeof CSS === "undefined" || CSS.supports("color", value.trim());
}

export function ColorField({ label, value, onChange }: { label: string; value: string; onChange: (value: string) => void }) {
  return (
    <Field label={label} error={value.trim() && !isColor(value) ? "Not a colour" : null}>
      {({ id, describedBy, invalid }) => (
        <div className={styles.color}>
          <input
            type="color"
            aria-label={`Pick ${label.toLowerCase()} colour`}
            value={pickerValue(value)}
            onChange={(event) => onChange(event.currentTarget.value)}
          />
          <input
            id={id}
            className={`${fieldStyles.input} ${fieldStyles.mono}`}
            maxLength={32}
            value={value}
            onChange={(event) => onChange(event.currentTarget.value)}
            aria-describedby={describedBy}
            aria-invalid={invalid}
          />
        </div>
      )}
    </Field>
  );
}
