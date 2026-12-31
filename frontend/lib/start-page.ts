import type { StartPageFields } from "@/lib/types";

/** Who finds a port on the own start page. People and groups are kept as user:1 and group:1. */
export interface StartPageDraft {
  mode: StartPageFields["start_page"];
  members: string[];
}

export function startPageOf(item?: Partial<StartPageFields> | null): StartPageDraft {
  return {
    mode: item?.start_page ?? "",
    members: [...(item?.start_page_groups ?? []).map((id) => `group:${id}`), ...(item?.start_page_users ?? []).map((id) => `user:${id}`)]
  };
}

export function startPageFields({ mode, members }: StartPageDraft): StartPageFields {
  const ids = (kind: string) => (mode === "some" ? members.filter((entry) => entry.startsWith(kind)).map((entry) => Number(entry.slice(kind.length))) : []);
  return { start_page: mode, start_page_groups: ids("group:"), start_page_users: ids("user:") };
}

export function startPageError({ mode, members }: StartPageDraft) {
  return mode === "some" && members.length === 0 ? "Choose somebody" : null;
}
