import { type Fact, Facts } from "@/components/ui/panel";
import styles from "./drawer-facts.module.css";

/** Facts that fill a drawer from edge to edge, the technical ones in a second block. */
export function DrawerFacts({ items, technical }: { items: Fact[]; technical?: Fact[] }) {
  return (
    <div className={styles.facts}>
      <Facts items={items} />
      {technical ? (
        <>
          <h3>Technical</h3>
          <Facts items={technical} />
        </>
      ) : null}
    </div>
  );
}
