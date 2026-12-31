"use client";

import { IconFileText } from "@tabler/icons-react";

import { Notice } from "@/components/ui/notice";
import { fileOf, type SetupSection, useSetupFile } from "@/lib/setup-file";
import styles from "./setup-file.module.css";

export function FileMark({ file }: { file?: string }) {
  return file ? <IconFileText className={styles.mark} role="img" aria-label={`From ${file}`} title={`From ${file}`} /> : null;
}

export function FromFile({ section, id }: { section: SetupSection; id?: number }) {
  const file = fileOf(useSetupFile(id !== undefined), section, id);
  return file ? <Notice tone="plain">Comes from {file}. Change it there.</Notice> : null;
}

export function SettingsFromFile() {
  const setup = useSetupFile();
  if (!setup?.settings.length) return null;
  const names = setup.settings.map((name) => name.replace(/^auth_/, "").replaceAll("_", " ")).join(", ");
  return (
    <Notice tone="plain">
      From {setup.file}: {names}
    </Notice>
  );
}
