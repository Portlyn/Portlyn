import { IconBox, IconDeviceDesktop, IconTerminal2 } from "@tabler/icons-react";
import { type ReactNode, useEffect, useState } from "react";

import type { AppIconData } from "@/lib/app-icons";
import { findAppSymbol } from "@/lib/app-symbols";
import { cx } from "@/lib/cx";
import type { ServiceKind } from "@/lib/types";
import styles from "./app-icon.module.css";

function glyphColor(icon: AppIconData) {
  const [r, g, b] = [0, 2, 4].map((start) => Number.parseInt(icon.hex.slice(start, start + 2), 16));
  return r * 0.299 + g * 0.587 + b * 0.114 > 175 ? "#18181b" : "#fff";
}

type FindLogo = (hint: string | undefined) => AppIconData | null;

let findLogo: FindLogo | null = null;

/** The logos are bigger than most pages, so they come after the page. */
function useLogos(): FindLogo | null {
  const [find, setFind] = useState<FindLogo | null>(() => findLogo);
  useEffect(() => {
    if (findLogo) {
      setFind(() => findLogo);
      return;
    }
    let shown = true;
    import("@/lib/app-icons")
      .then((logos) => {
        findLogo = logos.findAppIcon;
      })
      .catch(() => null)
      .then(() => shown && setFind(() => findLogo ?? (() => null)));
    return () => {
      shown = false;
    };
  }, []);
  return find;
}

/** The logo of a known app on its own colour, or a neutral symbol. The first hint that says something counts. */
export function AppIcon({ hints, kind, large }: { hints: Array<string | undefined>; kind?: ServiceKind; large?: boolean }) {
  const findAppIcon = useLogos();
  if (kind === "ssh" || kind === "vnc") {
    return <IconTile large={large}>{kind === "ssh" ? <IconTerminal2 /> : <IconDeviceDesktop />}</IconTile>;
  }
  if (!findAppIcon) {
    return <IconTile large={large} />;
  }
  for (const hint of hints) {
    const logo = findAppIcon(hint);
    if (logo) {
      return (
        <IconTile large={large} color={`#${logo.hex}`}>
          <svg viewBox="0 0 24 24" fill={glyphColor(logo)} role="presentation">
            <path d={logo.path} />
          </svg>
        </IconTile>
      );
    }
    const symbol = findAppSymbol(hint);
    if (symbol) {
      return (
        <IconTile large={large} color={symbol.color}>
          <symbol.icon color="#fff" />
        </IconTile>
      );
    }
  }
  return (
    <IconTile large={large}>
      <IconBox />
    </IconTile>
  );
}

export function IconTile({ children, large, color }: { children?: ReactNode; large?: boolean; color?: string }) {
  return (
    <span className={cx(styles.icon, large && styles.large)} style={color ? { background: color } : undefined} aria-hidden>
      {children}
    </span>
  );
}
