"use client";

import { IconArrowDown, IconArrowLeft, IconArrowRight, IconArrowUp, IconKeyboard } from "@tabler/icons-react";
import type { PointerEvent, ReactNode } from "react";

import { type TextKey, useT } from "@/lib/language";
import type { KeyName } from "./keys";
import styles from "./terminal.module.css";

const named: Array<{ key: KeyName; label: TextKey; face: ReactNode }> = [
  { key: "ArrowLeft", label: "terminal.left", face: <IconArrowLeft /> },
  { key: "ArrowUp", label: "terminal.up", face: <IconArrowUp /> },
  { key: "ArrowDown", label: "terminal.down", face: <IconArrowDown /> },
  { key: "ArrowRight", label: "terminal.right", face: <IconArrowRight /> }
];

/** Keys that the keyboard of a phone does not have. Tapping them keeps it open. */
export function KeyBar({
  ctrl,
  onCtrl,
  onKey,
  onText,
  onKeyboard
}: {
  ctrl: boolean;
  onCtrl: () => void;
  onKey: (key: KeyName) => void;
  onText: (text: string) => void;
  onKeyboard?: () => void;
}) {
  const t = useT();
  const keep = (event: PointerEvent) => event.preventDefault();
  return (
    <div className={styles.keys} role="toolbar" aria-label={t("terminal.keys")} onPointerDown={keep}>
      {onKeyboard ? (
        <button type="button" aria-label={t("terminal.keyboard")} onClick={onKeyboard}>
          <IconKeyboard />
        </button>
      ) : null}
      <button type="button" onClick={() => onKey("Escape")}>
        Esc
      </button>
      <button type="button" onClick={() => onKey("Tab")}>
        Tab
      </button>
      <button type="button" aria-pressed={ctrl} onClick={onCtrl}>
        Ctrl
      </button>
      {named.map(({ key, label, face }) => (
        <button key={key} type="button" aria-label={t(label)} onClick={() => onKey(key)}>
          {face}
        </button>
      ))}
      {["/", "|", "-", "~"].map((text) => (
        <button key={text} type="button" onClick={() => onText(text)}>
          {text}
        </button>
      ))}
    </div>
  );
}
