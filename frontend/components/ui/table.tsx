"use client";

import Link from "next/link";
import type { CSSProperties, ReactNode } from "react";

import { FileMark } from "@/components/setup-file/from-file";
import { EmptyRow } from "@/components/ui/empty";
import { cx } from "@/lib/cx";
import { useT } from "@/lib/language";
import { fileOf, type SetupSection, useSetupFile } from "@/lib/setup-file";
import styles from "./table.module.css";

export interface Column<T> {
  key: string;
  label: string;
  /** Grid track, for example "minmax(0, 1fr)" or "150px". */
  width: string;
  /**
   * Where the column is still shown. "all" also appears on phones, next to the
   * name. "tablet" disappears on phones, "desktop" also on tablets.
   */
  show?: "all" | "tablet" | "desktop";
  align?: "end";
  wrap?: boolean;
  render: (item: T) => ReactNode;
}

export interface MainCell {
  title: ReactNode;
  sub?: ReactNode;
  icon?: ReactNode;
  href?: string;
  /** Opens the address in a new tab. */
  external?: boolean;
  onClick?: () => void;
}

export function DataTable<T>({
  items,
  rowKey,
  mainLabel,
  mainWidth = "minmax(0, 1.7fr)",
  main,
  columns,
  actions,
  empty,
  section
}: {
  items: T[];
  rowKey: (item: T) => string | number;
  mainLabel?: string;
  mainWidth?: string;
  main: (item: T) => MainCell;
  columns: Column<T>[];
  actions?: (item: T) => ReactNode;
  empty: ReactNode;
  /** Marks the rows that come from the setup file. */
  section?: SetupSection;
}) {
  const t = useT();
  const setup = useSetupFile(section !== undefined);
  if (items.length === 0) {
    return <EmptyRow>{empty}</EmptyRow>;
  }
  const tail = actions ? ["var(--control)"] : [];
  const template = {
    "--columns": [mainWidth, ...columns.map((column) => column.width), ...tail].join(" "),
    "--columns-tablet": [
      mainWidth,
      ...columns.filter((column) => column.show !== "desktop").map((column) => column.width),
      ...tail
    ].join(" ")
  } as CSSProperties;
  const visibility = (column: Column<T>) =>
    column.show === "desktop" ? styles.wide : column.show === "tablet" ? styles.medium : styles.phone;

  return (
    <div role="table" style={template}>
      <div role="row" className={styles.head}>
        <span role="columnheader">{mainLabel ?? t("field.name")}</span>
        {columns.map((column) => (
          <span role="columnheader" key={column.key} className={cx(visibility(column), column.align && styles.end)}>
            {column.label}
          </span>
        ))}
        {actions ? <span role="columnheader" aria-label={t("action.actions")} className={styles.end} /> : null}
      </div>
      {items.map((item) => {
        const cell = main(item);
        const title = (
          <>
            {cell.title}
            <FileMark file={fileOf(setup, section, rowKey(item))} />
          </>
        );
        return (
          <div role="row" key={rowKey(item)} className={cx(styles.row, (cell.href || cell.onClick) && styles.linked)}>
            <div role="cell" className={cx(styles.cell, styles.main)}>
              {cell.icon}
              <span>
                {cell.href ? (
                  <Link href={cell.href} className={styles.title} {...(cell.external && { target: "_blank", rel: "noreferrer" })}>
                    {title}
                  </Link>
                ) : cell.onClick ? (
                  <button type="button" className={styles.title} onClick={cell.onClick}>
                    {title}
                  </button>
                ) : (
                  <span className={styles.title}>{title}</span>
                )}
                {cell.sub ? <span className={styles.sub}>{cell.sub}</span> : null}
              </span>
            </div>
            {columns.map((column) => (
              <div
                role="cell"
                key={column.key}
                className={cx(styles.cell, visibility(column), column.align && styles.end, column.wrap && styles.wrap)}
              >
                {column.render(item)}
              </div>
            ))}
            {actions ? (
              <div role="cell" className={styles.actions}>
                {actions(item)}
              </div>
            ) : null}
          </div>
        );
      })}
    </div>
  );
}
