"use client";

import { IconArrowDown, IconArrowLeft, IconArrowRight, IconArrowUp, IconKeyboard } from "@tabler/icons-react";
import type { PointerEvent, ReactNode } from "react";

import type { KeyName } from "./keys";
import styles from "./terminal.module.css";

const named: Array<{ key: KeyName; label: string; face: ReactNode }> = [
  { key: "ArrowLeft", label: "Left", face: <IconArrowLeft /> },
  { key: "ArrowUp", label: "Up", face: <IconArrowUp /> },
  { key: "ArrowDown", label: "Down", face: <IconArrowDown /> },
  { key: "ArrowRight", label: "Right", face: <IconArrowRight /> }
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
  const keep = (event: PointerEvent) => event.preventDefault();
  return (
    <div className={styles.keys} role="toolbar" aria-label="Keys" onPointerDown={keep}>
      {onKeyboard ? (
        <button type="button" aria-label="Keyboard" onClick={onKeyboard}>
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
        <button key={key} type="button" aria-label={label} onClick={() => onKey(key)}>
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
