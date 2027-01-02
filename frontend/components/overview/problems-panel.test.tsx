import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { ProblemsPanel } from "./problems-panel";

vi.mock("@/components/lockdown/lockdown-button", () => ({ LockdownButton: () => null }));

it("keeps a large outage short until asked", () => {
  const problems = Array.from({ length: 9 }, (_, index) => ({ key: String(index), tone: "bad" as const, title: `Service ${index} does not answer`, area: "Service" }));
  render(<ProblemsPanel problems={problems} services={[]} requests={[]} onAnswered={async () => undefined} />);
  expect(screen.getAllByText(/does not answer/)).toHaveLength(6);
  expect(screen.getByText("3 more")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Show all" }));
  expect(screen.getAllByText(/does not answer/)).toHaveLength(9);
});
