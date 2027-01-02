"use client";

import { useEffect, useState } from "react";

import { apiFetch } from "@/lib/api";

export interface SetupFile {
  file?: string;
  problem?: string;
  notes: string[];
  entries: Partial<Record<SetupSection, number[]>>;
  settings: string[];
}

export type SetupSection =
  | "nodes"
  | "networks"
  | "users"
  | "groups"
  | "sign_in_providers"
  | "client_authorities"
  | "dns_providers"
  | "domains"
  | "service_groups"
  | "services"
  | "ports"
  | "webhooks";

export interface SetupField {
  name: string;
  from?: string;
  to?: string;
  secret?: boolean;
}

export interface SetupChange {
  action: "create" | "change" | "delete";
  section: SetupSection | "settings";
  kind: string;
  name: string;
  id?: number;
  fields?: SetupField[];
}

export interface SetupResult {
  applied: boolean;
  changes: SetupChange[];
  notes: string[];
}

const MAX_AGE = 15_000;
let latest: { at: number; answer: Promise<SetupFile> } | undefined;

function load() {
  if (!latest || Date.now() - latest.at > MAX_AGE) {
    latest = { at: Date.now(), answer: apiFetch<SetupFile>("/api/v1/setup-file") };
  }
  return latest.answer;
}

/** What comes from the setup file. Several parts of a page share one request. */
export function useSetupFile(enabled = true) {
  const [setup, setSetup] = useState<SetupFile | null>(null);
  useEffect(() => {
    if (!enabled) return;
    let current = true;
    load().then(
      (answer) => current && setSetup(answer),
      () => undefined
    );
    return () => {
      current = false;
    };
  }, [enabled]);
  return setup;
}

/** The name of the file an entry comes from. */
export function fileOf(setup: SetupFile | null, section?: SetupSection, id?: number | string) {
  return section && setup?.entries[section]?.includes(Number(id)) ? setup.file : undefined;
}

export function changeTitle(change: SetupChange) {
  const verb = { create: "New", change: "Change", delete: "Delete" }[change.action];
  return change.section === "settings" ? "Change setting" : `${verb} ${change.kind} ${change.name}`;
}

export function fieldText({ name, from, to, secret }: SetupField) {
  const label = name.replaceAll("_", " ").replaceAll(".", ", ");
  if (secret) return `${label}: new secret`;
  if (!to) return `${label}: no longer ${from}`;
  return from ? `${label}: ${to} instead of ${from}` : `${label}: ${to}`;
}
