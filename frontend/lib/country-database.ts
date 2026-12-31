import type { Tone } from "@/components/ui/status";

export interface CountryDatabase {
  enabled: boolean;
  state: "off" | "loading" | "ready" | "outdated" | "failed";
  automatic: boolean;
  updating: boolean;
  source?: "ip-location-db" | "db-ip" | "upload" | "file";
  operator_source?: string;
  built_at?: string;
  checked_at?: string;
  error?: string;
  error_host?: string;
  /** Services and ports with rules for countries or operators. */
  used_by: number;
}

const day = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });

export function problemText({ error, error_host }: Pick<CountryDatabase, "error" | "error_host">) {
  const file = error_host ? `the file from ${error_host}` : "the file";
  switch (error) {
    case "unreachable":
      return `${error_host} does not answer`;
    case "missing":
      return error_host ? `${error_host} no longer has the file` : "there is no file with countries";
    case "checksum":
      return `${file} arrived damaged`;
    case "invalid":
      return `${file} cannot be used`;
    case "disk":
      return "the disk is full or read-only";
    case "file":
      return "the file on the server cannot be read";
    default:
      return "";
  }
}

/** One line that says whether countries and operators can be looked up. */
export function databaseState(database: CountryDatabase): { tone: Tone; text: string } {
  const date = database.built_at ? day.format(new Date(database.built_at)) : "";
  switch (database.state) {
    case "off":
      return { tone: "off", text: "Off" };
    case "loading":
      return { tone: "wait", text: "Loading" };
    case "outdated":
      return { tone: "warn", text: `Not updated since ${date}` };
    case "failed":
      return { tone: "bad", text: ["Could not be loaded", problemText(database)].filter(Boolean).join(", ") };
    default:
      return { tone: "ok", text: `${{ upload: "Uploaded file, from", file: "Own file, from" }[database.source as string] ?? "From"} ${date}` };
  }
}

/** The licence of DB-IP asks for a link wherever its data is shown. */
export function needsCredit(database: CountryDatabase) {
  return database.source === "db-ip" || database.operator_source === "db-ip";
}
