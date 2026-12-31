import { LinkButton } from "@/components/ui/button";
import { Notice } from "@/components/ui/notice";
import type { TunnelSettings } from "@/lib/types";

/** `needed` says whether something was set up that depends on the tunnel. */
export function TunnelNotice({ tunnel, needed }: { tunnel: TunnelSettings | null; needed: boolean }) {
  if (!tunnel || !needed) {
    return null;
  }
  const action = <LinkButton href="/settings?area=tunnel">Tunnel settings</LinkButton>;
  if (!tunnel.enabled) {
    return (
      <Notice tone="warn" action={action}>
        The tunnel is off. Nodes and devices cannot connect.
      </Notice>
    );
  }
  return tunnel.error ? <Notice action={action}>The tunnel is not running, {tunnel.error}.</Notice> : null;
}
