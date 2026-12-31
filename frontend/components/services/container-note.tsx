import { Notice } from "@/components/ui/notice";
import type { ContainerService } from "@/lib/containers";

export function ContainerNote({ link }: { link: ContainerService | null }) {
  if (!link?.by_label) return null;
  return (
    <Notice tone={link.problem ? "warn" : "plain"}>
      Set by the labels of the container {link.container}.{link.problem ? ` ${sentence(link.problem)}` : ""}
    </Notice>
  );
}

function sentence(text: string) {
  return `${text.charAt(0).toUpperCase()}${text.slice(1).replace(/\.$/, "")}.`;
}
