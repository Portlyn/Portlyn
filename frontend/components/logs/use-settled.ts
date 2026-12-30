"use client";

import { useEffect, useState } from "react";

/** The value once it has not changed for a moment, for search fields. */
export function useSettled<T>(value: T, delay = 300) {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = window.setTimeout(() => setSettled(value), delay);
    return () => window.clearTimeout(timer);
  }, [value, delay]);
  return settled;
}
