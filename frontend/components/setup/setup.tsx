"use client";

import { useState } from "react";

import { useAuthConfig } from "@/components/auth/use-auth-config";
import { AccountStep } from "@/components/setup/account-step";
import { DomainStep } from "@/components/setup/domain-step";
import { FactorStep } from "@/components/setup/factor-step";
import { type SetupStep, stepsFor } from "@/components/setup/steps";
import { LoadingPage } from "@/components/ui/empty";
import { useT } from "@/lib/language";
import type { User } from "@/lib/types";
import styles from "./setup.module.css";

export interface SetupUpdates {
  user?: User;
  dismissed?: boolean;
}

/**
 * The first setup of an account. `onComplete` loads the account again. The page
 * goes away as soon as the server asks for nothing more.
 */
export function Setup({ user, onComplete }: { user: User; onComplete: (updates?: SetupUpdates) => Promise<void> }) {
  const t = useT();
  const config = useAuthConfig();
  const [steps] = useState(() => stepsFor(user));
  const [step, setStep] = useState<SetupStep>(steps[0]);

  if (!config) {
    return <LoadingPage />;
  }
  const position = steps.indexOf(step);
  const frame = {
    ui: config.ui,
    progress:
      steps.length > 1 && position >= 0 ? (
        <div className={styles.progress} role="img" aria-label={t("setup.step", { step: position + 1, total: steps.length })}>
          {steps.map((item, index) => (
            <i key={item} data-done={index <= position || undefined} />
          ))}
        </div>
      ) : null
  };

  if (step === "account") {
    return (
      <AccountStep
        frame={frame}
        user={user}
        onSaved={async (updated) => {
          await onComplete({ user: { ...updated, bootstrap_dismissed: user.bootstrap_dismissed } });
          setStep("factor");
        }}
      />
    );
  }
  if (step === "factor") {
    return (
      <FactorStep
        frame={frame}
        user={user}
        passkeys={config.passkeys_here}
        onAdded={() => (user.role === "admin" ? setStep("domain") : void onComplete())}
        onSkipped={() => onComplete({ dismissed: true })}
      />
    );
  }
  return <DomainStep frame={frame} onDone={() => void onComplete()} />;
}
