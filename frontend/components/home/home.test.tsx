import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { MyApp } from "@/components/home/apps";
import { Home } from "@/components/home/home";
import type { MyServer } from "@/components/home/servers";
import { apiFetch } from "@/lib/api";

vi.mock("@/lib/api", async (original) => ({ ...(await original<object>()), apiFetch: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ push: vi.fn() }) }));

const app = (id: number, name: string, over: Partial<MyApp> = {}): MyApp => ({ id, name, host: `${name.toLowerCase()}.example.com`, path: "/", down: false, pinned: false, ...over });
const server = (id: number, name: string, over: Partial<MyServer> = {}): MyServer => ({ id, name, game: "", address: `play.example.com:${id}`, join: false, refused: false, ...over });
const online = (players: number, max_players = 20) => ({ online: true, players, max_players });

let servers: MyServer[];
let sent: string[];

beforeEach(() => {
  sent = [];
  servers = [
    server(1, "Survival", { status: online(4) }),
    server(2, "Quiet", { status: online(0) }),
    server(3, "Broken", { status: { ...online(0), online: false } }),
    server(4, "Friends", { join: true, status: online(1) })
  ];
  vi.mocked(apiFetch).mockImplementation(async (path, init) => {
    if (init?.method) {
      sent.push(`${init.method} ${path}`);
      servers = servers.map((item) => (path.includes(`/${item.id}/`) ? { ...item, join: false } : item));
      return { ipv4: false, ipv6: true, missing_ipv4: true };
    }
    return path.endsWith("/ports")
      ? { ports: servers }
      : { apps: [app(1, "Photos", { asleep: true }), app(2, "Books", { needs: "device" }), app(3, "Bank", { needs: "certificate", down: true }), app(4, "Wiki", { down: true }), app(5, "Mail")] };
  });
});

afterEach(cleanup);

const rowOf = async (name: string) => within((await screen.findByText(name)).closest("li") as HTMLElement);

describe("Home", () => {
  it("says who is playing and what does not answer", async () => {
    render(<Home />);
    expect((await rowOf("Survival")).getByText("4 playing")).toBeInTheDocument();
    expect((await rowOf("Quiet")).getByText("Nobody on")).toBeInTheDocument();
    expect((await rowOf("Broken")).getByText("Not answering")).toBeInTheDocument();
    expect((await rowOf("Survival")).getByText("play.example.com:1")).toBeInTheDocument();
    expect((await rowOf("Survival")).getByRole("button", { name: "Copy address: Survival" })).toBeInTheDocument();
  });

  it("tells beforehand what an app needs", async () => {
    render(<Home />);
    expect((await rowOf("Photos")).getByText("Asleep")).toBeInTheDocument();
    expect((await rowOf("Books")).getByText("Only on connected devices")).toBeInTheDocument();
    expect((await rowOf("Bank")).getByText("Needs a certificate")).toBeInTheDocument();
    expect((await rowOf("Wiki")).getByText("Not answering")).toBeInTheDocument();
    expect((await rowOf("Mail")).getByText("mail.example.com")).toBeInTheDocument();
  });

  it("joins without a link", async () => {
    render(<Home />);
    fireEvent.click((await rowOf("Friends")).getByRole("button", { name: "Join Friends" }));
    expect(await screen.findByRole("button", { name: "Copy address: Friends" })).toBeInTheDocument();
    expect(sent).toEqual(["POST /api/v1/me/ports/4/join"]);
    expect(await screen.findByText(/Only your IPv6 address is known/)).toBeInTheDocument();
  });

  it.each([{ key: "/" }, { key: "k", ctrlKey: true }])("finds apps and game servers with $key", async (keys) => {
    render(<Home />);
    await screen.findByText("Survival");
    fireEvent.keyDown(window, keys);
    const field = screen.getByRole("searchbox");
    expect(field).toHaveFocus();
    fireEvent.change(field, { target: { value: "wik" } });
    expect(screen.queryByText("Survival")).toBeNull();
    const opened = vi.fn((event: Event) => event.preventDefault());
    screen.getByText("Wiki").closest("a")?.addEventListener("click", opened);
    fireEvent.keyDown(field, { key: "Enter" });
    expect(opened).toHaveBeenCalledOnce();
    fireEvent.change(field, { target: { value: "surv" } });
    expect(screen.queryByText("Wiki")).toBeNull();
    expect(screen.getByText("Survival")).toBeInTheDocument();
    fireEvent.change(field, { target: { value: "nothing" } });
    expect(screen.getByText("Nothing found.")).toBeInTheDocument();
    fireEvent.keyDown(field, { key: "Escape" });
    await waitFor(() => expect(screen.getByText("Wiki")).toBeInTheDocument());
  });
});
