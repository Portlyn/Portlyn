import { countryName } from "@/lib/countries";
import { operatorName } from "@/lib/limits";
import type { AccessRule } from "@/lib/types";

/** What the numbers in lists and rules stand for. */
export interface PlaceNames {
  networks: ReadonlyMap<number, string>;
  operators: ReadonlyMap<number, string>;
}

const REFERENCE = /^(network|country|as):(.+)$/;

/** Turns "network:3", "country:DE" and "as:3320" into something to read. Addresses stay as they are. */
export function placeName(value: string, names: PlaceNames) {
  const [, kind, id] = REFERENCE.exec(value) ?? [];
  if (kind === "network") return names.networks.get(Number(id)) ?? `Network ${id}`;
  if (kind === "country") return countryName(id);
  if (kind === "as") return operatorName(Number(id), names.operators.get(Number(id)));
  return value;
}

export function operatorsIn(rules: AccessRule[]) {
  const numbers = rules.flatMap((rule) => rule.sources.map((source) => /^!?as:(\d+)$/.exec(source)?.[1]));
  return [...new Set(numbers.filter((number) => number !== undefined).map(Number))];
}

export function splitSources(sources: string[]) {
  return {
    from: sources.filter((source) => !source.startsWith("!")),
    except: sources.filter((source) => source.startsWith("!")).map((source) => source.slice(1).trim())
  };
}

export function joinSources(from: string[], except: string[]) {
  return [...from, ...except.map((source) => `!${source}`)];
}

export type Requests = "any" | "read" | "change" | "own";

const methods: Record<"any" | "read" | "change", string[]> = {
  any: [],
  read: ["GET", "HEAD", "OPTIONS"],
  change: ["POST", "PUT", "PATCH", "DELETE"]
};

export function requestsOf(rule: Pick<AccessRule, "methods">): Requests {
  const chosen = [...(rule.methods ?? [])].sort().join();
  const found = Object.entries(methods).find(([, list]) => [...list].sort().join() === chosen);
  return (found?.[0] as Requests | undefined) ?? "own";
}

export function methodsFor(requests: Requests, rule: Pick<AccessRule, "methods">) {
  return requests === "own" ? (rule.methods ?? []) : methods[requests];
}

const either = new Intl.ListFormat("en-GB", { type: "disjunction" });

const pathNames = (paths: string[]) => either.format(paths.length > 6 ? [...paths.slice(0, 4), `${paths.length - 4} more`] : paths);

/** The rule as a sentence, for example "Refuse everyone except from Germany on /admin". */
export function ruleSentence(rule: AccessRule, names: PlaceNames) {
  const { from, except } = splitSources(rule.sources);
  const list = (values: string[]) => either.format(values.map((value) => placeName(value, names)));
  const who = `${from.length ? `visitors from ${list(from)}` : "everyone"}${except.length ? `${from.length ? "," : ""} except from ${list(except)}` : ""}`;
  const requests = { any: "", read: " for reading", change: " for changes", own: ` for ${either.format(rule.methods ?? [])}` }[requestsOf(rule)];
  const where = `${rule.paths.length ? ` on ${pathNames(rule.paths)}` : ""}${requests}`;
  if (rule.action === "allow") return `Let in ${who}${where}`;
  if (rule.action === "deny") return `Refuse ${who}${where}`;
  return `Ask ${who}${from.length && except.length ? "," : ""} to sign in${where}`;
}
