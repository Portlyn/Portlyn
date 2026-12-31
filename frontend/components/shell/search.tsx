"use client";

import { Autocomplete } from "@base-ui/react/autocomplete";
import { Dialog } from "@base-ui/react/dialog";
import { IconSearch } from "@tabler/icons-react";
import { useRouter } from "next/navigation";
import { useEffect, useMemo, useState } from "react";

import { type Entry, type EntryGroup, find, type Known, knownEntries, pageEntries } from "@/components/shell/search-entries";
import dialog from "@/components/ui/dialog.module.css";
import { apiFetch } from "@/lib/api";
import styles from "./search.module.css";

const sources: Record<keyof Known, string> = {
  services: "services",
  ports: "port-forwards",
  domains: "domains",
  nodes: "nodes",
  devices: "clients",
  users: "users",
  groups: "groups"
};

function isTyping(target: EventTarget | null) {
  return target instanceof HTMLElement && (target.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName));
}

/** Opens with Ctrl+K, Cmd+K or a slash. */
export function useSearchShortcut(open: () => void, enabled: boolean) {
  useEffect(() => {
    if (!enabled) return;
    const listen = (event: KeyboardEvent) => {
      const combination = (event.ctrlKey || event.metaKey) && !event.altKey && !event.shiftKey && event.key.toLowerCase() === "k";
      if (combination || (event.key === "/" && !event.ctrlKey && !event.metaKey && !event.altKey && !isTyping(event.target))) {
        event.preventDefault();
        open();
      }
    };
    window.addEventListener("keydown", listen);
    return () => window.removeEventListener("keydown", listen);
  }, [open, enabled]);
}

function useKnown(open: boolean) {
  const [known, setKnown] = useState<Partial<Known>>({});
  useEffect(() => {
    if (!open) return;
    for (const [name, path] of Object.entries(sources)) {
      apiFetch<never[]>(`/api/v1/${path}`)
        .then((items) => setKnown((before) => ({ ...before, [name]: items })))
        .catch(() => undefined);
    }
  }, [open]);
  return known;
}

export function Search({ open, onClose }: { open: boolean; onClose: () => void }) {
  const router = useRouter();
  const [query, setQuery] = useState("");
  const known = useKnown(open);
  const groups = useMemo(() => find([...knownEntries(known), pageEntries()], query), [known, query]);

  const go = (entry: Entry) => {
    onClose();
    router.push(entry.href);
  };

  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => (next ? undefined : onClose())}
      onOpenChangeComplete={(next) => (next ? undefined : setQuery(""))}
    >
      <Dialog.Portal>
        <Dialog.Backdrop className={dialog.backdrop} />
        <Dialog.Popup className={styles.popup} aria-label="Search">
          <Autocomplete.Root
            open
            inline
            mode="none"
            autoHighlight="always"
            keepHighlight
            items={groups}
            value={query}
            onValueChange={setQuery}
            itemToStringValue={(entry: Entry) => entry.label}
          >
            <div className={styles.field}>
              <IconSearch />
              <Autocomplete.Input placeholder="Search" aria-label="Search" />
            </div>
            <Autocomplete.Empty className={styles.none}>{groups.length === 0 ? "Nothing found." : null}</Autocomplete.Empty>
            <Autocomplete.List className={styles.list}>
              {(group: EntryGroup) => (
                <Autocomplete.Group key={group.label} items={group.items} className={styles.group}>
                  <Autocomplete.GroupLabel className={styles.label}>{group.label}</Autocomplete.GroupLabel>
                  <Autocomplete.Collection>
                    {(entry: Entry) => (
                      <Autocomplete.Item key={entry.id} value={entry} className={styles.item} onClick={() => go(entry)}>
                        <span>{entry.label}</span>
                        {entry.sub ? <small>{entry.sub}</small> : null}
                      </Autocomplete.Item>
                    )}
                  </Autocomplete.Collection>
                </Autocomplete.Group>
              )}
            </Autocomplete.List>
          </Autocomplete.Root>
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
