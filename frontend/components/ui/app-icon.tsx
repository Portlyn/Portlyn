import { IconBox } from "@tabler/icons-react";
import type { ReactNode } from "react";

import { type AppIconData, findAppIcon } from "@/lib/app-icons";
import { cx } from "@/lib/cx";
import styles from "./app-icon.module.css";

function glyphColor(icon: AppIconData) {
  const [r, g, b] = [0, 2, 4].map((start) => Number.parseInt(icon.hex.slice(start, start + 2), 16));
  return r * 0.299 + g * 0.587 + b * 0.114 > 175 ? "#18181b" : "#fff";
}

/** The logo of a known app on its own colour, or a neutral symbol. */
export function AppIcon({ hints, large }: { hints: Array<string | undefined>; large?: boolean }) {
  const icon = findAppIcon(...hints);
  if (!icon) {
    return (
      <IconTile large={large}>
        <IconBox />
      </IconTile>
    );
  }
  return (
    <span className={cx(styles.icon, large && styles.large)} style={{ background: `#${icon.hex}` }} aria-hidden>
      <svg viewBox="0 0 24 24" fill={glyphColor(icon)} role="presentation">
        <path d={icon.path} />
      </svg>
    </span>
  );
}

export function IconTile({ children, large }: { children: ReactNode; large?: boolean }) {
  return (
    <span className={cx(styles.icon, large && styles.large)} aria-hidden>
      {children}
    </span>
  );
}
