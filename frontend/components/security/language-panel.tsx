"use client";

import { useState } from "react";

import { Panel, PanelHead } from "@/components/ui/panel";
import { Select } from "@/components/ui/select";
import { saveLanguage } from "@/lib/auth";
import { chooseLanguage, chosenLanguage, isLanguage, languages, useAdminArea, useT } from "@/lib/language";
import { useAction } from "@/lib/use-action";

const options = Object.entries(languages).map(([value, label]) => ({ value, label }));

/** Admins read this page in English, for them it is the language of sign-in pages and emails. */
export function LanguagePanel() {
  const t = useT();
  const admin = useAdminArea();
  const [value, setValue] = useState<string>(chosenLanguage);
  const { busy, run } = useAction();

  const choose = async (next: string | null) => {
    if (!isLanguage(next)) return;
    const before = value;
    setValue(next);
    if (await run(() => saveLanguage(next), t("account.languageFailed"))) {
      await chooseLanguage(next, true);
    } else {
      setValue(before);
    }
  };

  return (
    <Panel>
      <PanelHead title={admin ? "Language of sign-in pages and emails" : t("account.language")}>
        <Select bare label={t("account.language")} value={value} onChange={(next) => void choose(next)} options={options} disabled={busy} />
      </PanelHead>
    </Panel>
  );
}
