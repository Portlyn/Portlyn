"use client";

import { createContext, useContext, useSyncExternalStore } from "react";

import en from "@/locales/en.json";

export type TextKey = keyof typeof en;
type Messages = Record<TextKey, string>;
type Values = Record<string, string | number>;

/** To add a language, put its file into locales and name it in these two lists. */
export const languages = {
  de: "Deutsch",
  en: "English",
  es: "Español",
  fr: "Français",
  it: "Italiano",
  nl: "Nederlands",
  pl: "Polski",
  pt: "Português"
};
export type Language = keyof typeof languages;

const files: Record<Exclude<Language, "en">, () => Promise<{ default: Messages }>> = {
  de: () => import("@/locales/de.json"),
  es: () => import("@/locales/es.json"),
  fr: () => import("@/locales/fr.json"),
  it: () => import("@/locales/it.json"),
  nl: () => import("@/locales/nl.json"),
  pl: () => import("@/locales/pl.json"),
  pt: () => import("@/locales/pt.json")
};

export interface Speech {
  language: Language;
  t: (key: TextKey, values?: Values) => string;
  /** Day and time, or `empty` when there is none. */
  date: (value: string | null | undefined, empty: string) => string;
}

const KEY = "portlyn-language";
/** Set when somebody chose a language before signing in. */
const FRESH = "portlyn-language-new";
const COOKIE = "portlyn_language";

export function isLanguage(value: unknown): value is Language {
  return typeof value === "string" && Object.hasOwn(languages, value);
}

const baseOf = (tag: string) => tag.toLowerCase().split("-")[0];

function browserTags(): readonly string[] {
  return typeof navigator === "undefined" ? [] : (navigator.languages ?? [navigator.language]);
}

export function pickLanguage(tags: readonly string[]): Language {
  return tags.map(baseOf).find(isLanguage) ?? "en";
}

function speechOf(language: Language, messages: Messages): Speech {
  // The browser may name a region, which decides how dates look.
  const locale = browserTags().find((tag) => baseOf(tag) === language) ?? language;
  return {
    language,
    t: (key, values) => (values ? messages[key].replace(/\{(\w+)\}/g, (all, name) => String(values[name] ?? all)) : messages[key]),
    date: (value, empty) => {
      const time = value ? new Date(value).getTime() : 0;
      return time > 0 ? new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(time) : empty;
    }
  };
}

const english = speechOf("en", en);

export async function loadSpeech(language: Language): Promise<Speech> {
  return language === "en" ? english : speechOf(language, (await files[language]()).default);
}

let chosen: Speech = english;
let admin = false;
const listeners = new Set<() => void>();

const current = () => (admin ? english : chosen);

function changed() {
  document.documentElement.lang = current().language;
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => void listeners.delete(listener);
}

/** The admin area is English only. */
export function setAdminArea(value: boolean) {
  if (admin !== value) {
    admin = value;
    changed();
  }
}

export function useAdminArea() {
  return useSyncExternalStore(
    subscribe,
    () => admin,
    () => false
  );
}

let wanted: Language = "en";

async function speak(language: Language) {
  wanted = language;
  try {
    const speech = await loadSpeech(language);
    if (wanted === language) {
      chosen = speech;
      changed();
    }
  } catch {
    // The file could not be loaded, the page stays in the language it has.
  }
}

function stored(key: string) {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}

/** Keeps the choice in this browser. The cookie tells the pages of the services on the same domain. */
function remember(language: Language) {
  try {
    window.localStorage.setItem(KEY, language);
  } catch {
    // Private windows may refuse storage. The language then lasts until reload.
  }
  const host = window.location.hostname;
  const parent = host.replace(/^[^.]+\./, "");
  const named = host.includes(".") && /[a-z]$/i.test(host);
  // Browsers refuse cookies for shared suffixes such as duckdns.org, then the own name has to do.
  for (const domain of named ? [parent, host] : [""]) {
    // biome-ignore lint/suspicious/noDocumentCookie: Safari and Firefox lack a stable cookie store on plain HTTP.
    document.cookie = `${COOKIE}=${language}${domain && `; domain=${domain}`}; path=/; max-age=31536000; samesite=lax`;
    if (document.cookie.split("; ").includes(`${COOKIE}=${language}`)) return;
  }
}

function cookieLanguage() {
  const prefix = `${COOKIE}=`;
  return document.cookie.split("; ").find((entry) => entry.startsWith(prefix))?.slice(prefix.length);
}

/** On the host of a service only the cookie knows what was chosen on the dashboard. */
function startLanguage(): Language {
  const kept = stored(KEY) ?? cookieLanguage();
  return isLanguage(kept) ? kept : pickLanguage(browserTags());
}

const started = typeof window === "undefined" ? Promise.resolve() : speak(startLanguage());

/** Pages for visitors wait for this before they show the first text. */
export function languageReady() {
  return started;
}

/** What the visitor reads, also in the admin area. */
export function chosenLanguage() {
  return wanted;
}

/** For the switch on the page. Without an account the choice is handed over at the next sign-in. */
export async function chooseLanguage(language: Language, signedIn: boolean) {
  remember(language);
  if (!signedIn) {
    try {
      window.localStorage.setItem(FRESH, "1");
    } catch {
      // Then the language of the account wins.
    }
  }
  await speak(language);
}

/** Brings browser and account together after signing in. `save` stores the language in the account. */
export async function adoptLanguage(ofAccount: string | undefined, save: (language: Language) => Promise<unknown>) {
  await started;
  const fresh = stored(FRESH) !== null;
  if (isLanguage(ofAccount) && !fresh) {
    if (ofAccount !== wanted) {
      remember(ofAccount);
      await speak(ofAccount);
    }
    return;
  }
  void save(wanted)
    .then(() => window.localStorage.removeItem(FRESH))
    .catch(() => undefined);
}

/** Shows a part of the page in another language, for the preview in the settings. */
export const SpeechContext = createContext<Speech | null>(null);

export function useSpeech(): Speech {
  const own = useContext(SpeechContext);
  const speech = useSyncExternalStore(subscribe, current, () => english);
  return own ?? speech;
}

/** Texts for components. They change together with the language. */
export function useT() {
  return useSpeech().t;
}

/** Texts outside of components. */
export function t(key: TextKey, values?: Values) {
  return current().t(key, values);
}

/** The API answers in English. In other languages people get the text of the page instead. */
export function speaksEnglish() {
  return current().language === "en";
}

export function hasText(key: string): key is TextKey {
  return Object.hasOwn(en, key);
}
