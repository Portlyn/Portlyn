import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { JoinView } from "@/components/join/join-view";
import { joinError } from "@/components/join/use-join";
import { ApiError } from "@/lib/api";
import { defaultAuthUI } from "@/lib/auth-ui";
import type { JoinView as View } from "@/lib/join";

vi.mock("@/components/providers", () => ({ useAuth: () => ({ user: null }) }));

afterEach(cleanup);

const base: View = { name: "Survival", expires_at: null, joined: true, ipv4: true, ipv6: false, missing_ipv4: false };

function show(view: View | null, over: { error?: string; checking?: boolean } = {}) {
  const join = vi.fn(async () => undefined);
  render(
    <JoinView ui={defaultAuthUI} view={view} error={over.error ?? null} busy={false} checking={over.checking ?? false} join={join} retry={() => undefined} />
  );
  return join;
}

describe("JoinView", () => {
  it("asks for a name first", () => {
    const join = show({ ...base, joined: false });
    fireEvent.click(screen.getByRole("button", { name: "Join" }));
    expect(join).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText("Your name"), { target: { value: " Tom " } });
    fireEvent.click(screen.getByRole("button", { name: "Join" }));
    expect(join).toHaveBeenCalledWith("Tom");
  });

  it("shows what to type and who is playing", () => {
    show({
      ...base,
      ports: [
        {
          name: "Survival",
          game: "minecraft-java",
          address: "play.example.com",
          paused: false,
          refused: false,
          status: { online: true, players: 3, max_players: 20, version: "1.21.4" }
        }
      ]
    });
    expect(screen.getByText("play.example.com")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Copy address" })).toBeInTheDocument();
    expect(screen.getByText("3 of 20 playing, 1.21.4")).toBeInTheDocument();
  });

  it("warns about IPv4 only after the check", () => {
    const view = { ...base, ipv4: false, ipv6: true, missing_ipv4: true };
    show(view, { checking: true });
    expect(screen.queryByText(/IPv6/)).toBeNull();
    cleanup();
    show(view);
    expect(screen.getByText(/Only your IPv6 address is known/)).toBeInTheDocument();
    cleanup();
    show({ ...view, ipv6: false });
    expect(screen.getByText(/cannot see your address/)).toBeInTheDocument();
  });

  it("explains a dead link", () => {
    show(null, { error: joinError(new ApiError("x", 404, "link_ended")) });
    expect(screen.getByText("This link does not work any more.")).toBeInTheDocument();
  });
});
