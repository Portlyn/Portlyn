import { PlaceValue } from "@/components/access/place-value";
import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import { formatRelative } from "@/lib/format";
import { fixOf, type Limits, refusalText } from "@/lib/limits";
import type { PortForwardStatus } from "@/lib/types";
import styles from "./ports.module.css";

/** Who was turned away last and why. The button changes the lists of the form around it. */
export function LastRefusal({
  refusal,
  limits,
  onChange
}: {
  refusal: PortForwardStatus["last_denied"];
  limits: Limits;
  onChange: (change: Partial<Limits>) => void;
}) {
  if (!refusal) return null;
  const fix = fixOf(refusal, limits);
  const reason = refusalText(refusal) ?? refusal.reason;
  return (
    <Notice tone="plain" action={fix ? <Button onClick={() => onChange(fix.change)}>{fix.label}</Button> : null}>
      <strong className={styles.refused}>
        {refusal.ip} refused {formatRelative(refusal.at)}
      </strong>
      {reason.charAt(0).toUpperCase() + reason.slice(1)}
      {refusal.country || refusal.asn ? <PlaceValue place={refusal} /> : null}
    </Notice>
  );
}
