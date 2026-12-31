"use client";

import { useEffect, useState } from "react";

import { displayName } from "@/components/users/users";
import { apiFetch } from "@/lib/api";

/** Everybody with an account by ID. Stays empty until they are loaded, or when they are not needed. */
export function usePeople(needed = true) {
  const [people, setPeople] = useState<Map<number, string>>(new Map());
  useEffect(() => {
    if (!needed) return;
    let current = true;
    apiFetch<Parameters<typeof displayName>[0][]>("/api/v1/users")
      .then((users) => current && setPeople(new Map(users.map((user) => [user.id, displayName(user)]))))
      .catch(() => undefined);
    return () => {
      current = false;
    };
  }, [needed]);
  return people;
}
