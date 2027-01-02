"use client";

import { IconWorld } from "@tabler/icons-react";

import styles from "@/components/auth/auth.module.css";
import { useAuth } from "@/components/providers";
import { saveLanguage } from "@/lib/auth";
import { chooseLanguage, isLanguage, type Language, languages, useAdminArea, useSpeech } from "@/lib/language";

/** At the bottom of pages for visitors. */
export function LanguageSwitch() {
  const { language, t } = useSpeech();
  const { user } = useAuth();
  if (useAdminArea()) {
    return null;
  }
  const choose = (next: Language) => {
    void chooseLanguage(next, Boolean(user));
    if (user) {
      void saveLanguage(next).catch(() => undefined);
    }
  };
  return (
    <div className={styles.language}>
      <IconWorld aria-hidden />
      {languages[language]}
      <select
        aria-label={t("account.language")}
        value={language}
        onChange={(event) => isLanguage(event.currentTarget.value) && choose(event.currentTarget.value)}
      >
        {Object.entries(languages).map(([value, name]) => (
          <option key={value} value={value} lang={value}>
            {name}
          </option>
        ))}
      </select>
    </div>
  );
}
