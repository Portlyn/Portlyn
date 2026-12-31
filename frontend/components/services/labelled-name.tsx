import { IconTag } from "@tabler/icons-react";

import styles from "./services.module.css";

/** Marks a service that was made by the labels of a container. */
export function LabelledName({ children }: { children: string }) {
  return (
    <>
      {children}
      <IconTag className={styles.tag} role="img" aria-label="Published by label" />
    </>
  );
}
