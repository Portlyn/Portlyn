import { CopyLine, Notice } from "@/components/ui/notice";
import styles from "./ports.module.css";

/** Shown when the hub runs in Docker and Compose does not pass the port on. */
export function MissingLines({ lines }: { lines: string[] | undefined }) {
  if (!lines?.length) return null;
  return (
    <Notice>
      <div className={styles.missing}>
        Docker does not pass this port on. Add this under ports in the Compose file of Portlyn and run docker compose up -d.
        <CopyLine value={lines.map((line) => `- "${line}"`).join("\n")} />
      </div>
    </Notice>
  );
}
