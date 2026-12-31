import { LinkButton } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import type { TunnelSettings } from "@/lib/types";

export function TunnelNotice({ tunnel }: { tunnel: TunnelSettings | null }) {
  if (!tunnel || (tunnel.enabled && tunnel.configured)) {
    return null;
  }
  return (
    <Notice tone="warn" action={<LinkButton href="/settings?area=tunnel">Set up tunnel</LinkButton>}>
      {tunnel.enabled ? "The tunnel has no public address yet." : "The tunnel is off."} Nodes and devices cannot connect.
    </Notice>
  );
}
