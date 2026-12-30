"use client";

import { useState } from "react";

/** State of a drawer or dialog. The item stays while the layer fades out, so its content does not jump. */
export function useLayer<T>() {
  const [item, setItem] = useState<T | null>(null);
  const [open, setOpen] = useState(false);
  return {
    item,
    open,
    show: (next: T | null) => {
      setItem(next);
      setOpen(true);
    },
    close: () => setOpen(false)
  };
}
