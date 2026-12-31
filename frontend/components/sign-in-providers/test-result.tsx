import { ssoMessage } from "@/components/auth/messages";
import styles from "@/components/sign-in-providers/sign-in-providers.module.css";
import { claimText, outcomeOf, roleOf } from "@/components/sign-in-providers/test-text";
import { Notice } from "@/components/ui/notice";
import { Facts } from "@/components/ui/panel";
import { Status } from "@/components/ui/status";
import { ApiError } from "@/lib/api";
import type { Trip } from "@/lib/sign-in-providers";

export function TestResult({ trip: { test, error } }: { trip: Trip }) {
  if (error) {
    return <Notice>{ssoMessage(new ApiError(error.message, 0, error.code))}</Notice>;
  }
  if (!test) {
    return null;
  }
  const outcome = outcomeOf(test);
  const groups = [...test.groups, ...test.groups_by_hand.map((name) => `${name} (by hand)`)];
  const role = roleOf(test);
  return (
    <div className={styles.result}>
      <Status tone={outcome.tone}>{outcome.title}</Status>
      {outcome.text ? <p>{outcome.text}</p> : null}
      {role ? (
        <Facts
          narrow
          items={[
            ["Role", role],
            ["Groups", groups.join(", ") || "None"]
          ]}
        />
      ) : null}
      <Facts
        narrow
        items={Object.entries(test.claims)
          .sort(([a], [b]) => a.localeCompare(b))
          .map(([name, value]) => [
            name,
            <span key={name} className={styles.value}>
              {claimText(value)}
            </span>
          ])}
      />
    </div>
  );
}
