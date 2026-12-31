"use client";

import { IconPlus, IconTrash } from "@tabler/icons-react";

import { Button } from "@/components/ui/button";
import { FieldRow, TextField } from "@/components/ui/field";
import { MultiSelect } from "@/components/ui/select";
import type { AccessWindow } from "@/lib/types";
import styles from "./services.module.css";

const days = ["monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"];
const dayName = (day: string) => day.charAt(0).toUpperCase() + day.slice(1);
const dayOptions = days.map((day) => ({ value: day, label: dayName(day) }));

export function hoursText(window: AccessWindow) {
  const chosen = days.filter((day) => window.days_of_week.includes(day));
  const short = chosen.map((day) => dayName(day).slice(0, 3));
  const first = days.indexOf(chosen[0]);
  const consecutive = chosen.length > 2 && chosen.every((day, index) => day === days[first + index]);
  const when =
    chosen.length === 0 || chosen.length === 7 ? "Every day" : consecutive ? `${short[0]} to ${short[short.length - 1]}` : short.join(", ");
  return `${when}, ${window.start_time} to ${window.end_time} (${window.timezone || "UTC"})`;
}

function newWindow(): AccessWindow {
  return {
    name: "",
    days_of_week: days.slice(0, 5),
    start_time: "09:00",
    end_time: "18:00",
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"
  };
}

export function HoursFields({ windows, onChange }: { windows: AccessWindow[]; onChange: (next: AccessWindow[]) => void }) {
  const change = (index: number, patch: Partial<AccessWindow>) =>
    onChange(windows.map((item, position) => (position === index ? { ...item, ...patch } : item)));
  return (
    <fieldset className={styles.group}>
      <legend>Hours</legend>
      {windows.map((window, index) => (
        <div key={index} className={styles.card}>
          <MultiSelect
            label="Days"
            placeholder="Every day"
            options={dayOptions}
            values={window.days_of_week}
            onChange={(days_of_week) => change(index, { days_of_week })}
          />
          <FieldRow>
            <TextField label="From" type="time" value={window.start_time} onChange={(start_time) => change(index, { start_time })} />
            <TextField label="To" type="time" value={window.end_time} onChange={(end_time) => change(index, { end_time })} />
          </FieldRow>
          <TextField label="Time zone" value={window.timezone} onChange={(timezone) => change(index, { timezone })} />
          <div className={styles.cardFoot}>
            <Button variant="quiet" onClick={() => onChange(windows.filter((_, position) => position !== index))}>
              <IconTrash />
              Remove
            </Button>
          </div>
        </div>
      ))}
      <Button onClick={() => onChange([...windows, newWindow()])}>
        <IconPlus />
        {windows.length === 0 ? "Limit to certain hours" : "Add hours"}
      </Button>
    </fieldset>
  );
}
