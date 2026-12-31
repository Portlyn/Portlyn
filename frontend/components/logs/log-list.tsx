"use client";

import { IconX } from "@tabler/icons-react";
import { type CSSProperties, Fragment, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { EmptyRow } from "@/components/ui/empty";
import { cx } from "@/lib/cx";
import { formatClock, formatDay, type LineTone } from "./format";
import styles from "./logs.module.css";

export interface LogColumn<T> {
  key: string;
  /** Grid track, for example "7ch". */
  width: string;
  /** Leaves the column out on phones. */
  roomy?: boolean;
  /** Shows the column only on wide screens. */
  wide?: boolean;
  align?: "end";
  quiet?: boolean;
  tone?: (item: T) => LineTone;
  render: (item: T) => ReactNode;
}

export interface LogDetail {
  title: string;
  body: ReactNode;
}

/**
 * One line per entry. The selected entry is explained in a column on the right,
 * on tablets and phones below its line.
 */
export function LogList<T>({
  items,
  rowKey,
  time,
  timeOnPhone,
  columns,
  selected,
  onSelect,
  detail,
  stacked,
  empty
}: {
  items: T[];
  rowKey: (item: T) => string;
  time: (item: T) => string;
  timeOnPhone?: boolean;
  columns: LogColumn<T>[];
  selected: T | null;
  onSelect: (item: T | null) => void;
  detail: (item: T) => LogDetail;
  /** Always explains an entry below its line, for lists without room at the side. */
  stacked?: boolean;
  empty: ReactNode;
}) {
  if (items.length === 0) {
    return <EmptyRow>{empty}</EmptyRow>;
  }
  const timeTrack = "8ch";
  const selectedKey = selected ? rowKey(selected) : null;
  const shown = selected ? detail(selected) : null;
  const narrow = stacked || shown !== null;
  const tracks = (wanted: LogColumn<T>[]) => [timeTrack, ...wanted.map((column) => column.width)].join(" ");
  const template = {
    "--tracks": tracks(columns.filter((column) => !column.wide)),
    "--tracks-wide": tracks(columns.filter((column) => !(column.wide && narrow))),
    "--tracks-phone": [
      ...(timeOnPhone ? [timeTrack] : []),
      ...columns.filter((column) => !column.roomy && !column.wide).map((column) => column.width)
    ].join(" ")
  } as CSSProperties;
  let lastDay = formatDay(new Date().toISOString());

  return (
    <div className={cx(styles.split, shown && !stacked && styles.open, stacked && styles.stacked)}>
      <div className={styles.lines} style={template}>
        {items.map((item) => {
          const key = rowKey(item);
          const day = formatDay(time(item));
          const newDay = day !== lastDay;
          lastDay = day;
          const current = key === selectedKey;
          return (
            <Fragment key={key}>
              {newDay ? <div className={styles.day}>{day}</div> : null}
              <button
                type="button"
                className={styles.line}
                aria-expanded={current}
                onClick={() => onSelect(current ? null : item)}
              >
                <span className={cx(styles.quiet, !timeOnPhone && styles.roomy)}>{formatClock(time(item))}</span>
                {columns.filter((column) => !(column.wide && narrow)).map((column) => (
                  <span
                    key={column.key}
                    className={cx(
                      column.wide && styles.wide,
                      column.quiet && styles.quiet,
                      column.roomy && styles.roomy,
                      column.align && styles.end,
                      styles[column.tone?.(item) ?? ""]
                    )}
                  >
                    {column.render(item)}
                  </span>
                ))}
              </button>
              {current ? <div className={styles.below}>{shown?.body}</div> : null}
            </Fragment>
          );
        })}
      </div>
      {shown && !stacked ? (
        <aside className={styles.side} aria-label={shown.title}>
          <div className={styles.sticky}>
            <div className={styles.sideHead}>
              <h3>{shown.title}</h3>
              <Button variant="quiet" iconOnly aria-label="Close" onClick={() => onSelect(null)}>
                <IconX />
              </Button>
            </div>
            {shown.body}
          </div>
        </aside>
      ) : null}
    </div>
  );
}
