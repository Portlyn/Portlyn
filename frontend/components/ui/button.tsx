"use client";

import Link from "next/link";
import type { ButtonHTMLAttributes, ComponentProps } from "react";

import { cx } from "@/lib/cx";
import styles from "./button.module.css";

export type ButtonVariant = "default" | "primary" | "danger" | "quiet" | "link";

interface Look {
  variant?: ButtonVariant;
  wide?: boolean;
  iconOnly?: boolean;
}

function look({ variant = "default", wide, iconOnly }: Look, className?: string) {
  return cx(styles.button, variant !== "default" && styles[variant], wide && styles.wide, iconOnly && styles.icon, className);
}

export function Button({
  variant,
  wide,
  iconOnly,
  busy,
  className,
  disabled,
  type = "button",
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & Look & { busy?: boolean }) {
  return (
    <button
      type={type}
      className={cx(look({ variant, wide, iconOnly }, className), busy && styles.busy)}
      disabled={disabled || busy}
      aria-busy={busy || undefined}
      {...props}
    />
  );
}

export function LinkButton({ variant, wide, iconOnly, className, ...props }: ComponentProps<typeof Link> & Look) {
  return <Link className={look({ variant, wide, iconOnly }, className)} {...props} />;
}

export function ExternalButton({ variant, wide, iconOnly, className, ...props }: ComponentProps<"a"> & Look) {
  return <a className={look({ variant, wide, iconOnly }, className)} target="_blank" rel="noopener noreferrer" {...props} />;
}
