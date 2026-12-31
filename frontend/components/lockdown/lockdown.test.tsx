import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { LockdownBanner } from "@/components/lockdown/lockdown-banner";
import { LockdownButton } from "@/components/lockdown/lockdown-button";
import type { Lockdown } from "@/lib/types";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("starts and ends a lockdown", async () => {
  let state: Lockdown = {
    active: false,
    changed_by: "",
    changed_at: "0001-01-01T00:00:00Z",
    services: ["Photos"],
    ports: [],
    stays_open: ["Status page"]
  };
  const sent: unknown[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string, init: RequestInit = {}) => {
      expect(path).toBe("/api/v1/system/lockdown");
      if (init.method === "PUT") {
        const change = JSON.parse(String(init.body)) as { active: boolean };
        sent.push(change);
        state = { ...state, ...change, changed_by: "lena@example.com", changed_at: "2026-12-31T10:00:00Z" };
      }
      return new Response(JSON.stringify(state));
    })
  );
  const click = (name: string) => act(async () => void fireEvent.click(screen.getByRole("button", { name })));

  await act(async () => {
    render(
      <>
        <LockdownBanner />
        <LockdownButton />
      </>
    );
  });
  expect(screen.queryByRole("alert")).toBeNull();
  await click("Lockdown");
  expect(screen.getByRole("alertdialog")).toHaveTextContent("Photos");
  expect(screen.getByRole("alertdialog")).toHaveTextContent("Status page");
  expect(sent).toEqual([]);
  await click("Start lockdown");
  expect(screen.getByRole("alert")).toHaveTextContent("lena@example.com");
  expect(screen.queryByRole("button", { name: "Lockdown" })).toBeNull();

  await click("End lockdown");
  await act(async () => {
    const buttons = screen.getAllByRole("button", { name: "End lockdown" });
    fireEvent.click(buttons[buttons.length - 1]);
  });
  expect(sent).toEqual([{ active: true }, { active: false }]);
  expect(screen.queryByRole("alert")).toBeNull();
});
