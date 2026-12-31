import { Button } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import type { ContainerService } from "@/lib/containers";

export function ContainerNote({ link, onKeepPaused }: { link: ContainerService | null; onKeepPaused: () => void }) {
  if (!link || !(link.by_label || link.problem)) return null;
  return (
    <Notice tone={link.problem ? "warn" : "plain"} action={link.paused ? <Button onClick={onKeepPaused}>Keep paused</Button> : undefined}>
      {link.by_label ? `Set by the labels of the container ${link.container}.` : `Container ${link.container}:`}
      {link.problem ? ` ${sentence(link.problem)}` : ""}
    </Notice>
  );
}

function sentence(text: string) {
  return `${text.charAt(0).toUpperCase()}${text.slice(1).replace(/\.$/, "")}.`;
}
