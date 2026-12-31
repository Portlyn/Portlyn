import { render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import InvitePage from "@/app/(auth)/invite/page";
import { ApiError } from "@/lib/api";

vi.mock("@/components/auth/use-auth-config", () => ({ useAuthConfig: () => ({ ui: {}, providers: [] }) }));
vi.mock("@/components/auth/frame", () => ({ AuthFrame: ({ note }: { note?: string }) => <p>{note}</p> }));
vi.mock("@/lib/people", () => ({ openInvitation: () => Promise.reject(new ApiError("invalid or missing fields: token", 400, "validation_error")) }));

it("says that a link was cut off", async () => {
  window.location.hash = "#cut";
  render(<InvitePage />);
  expect(await screen.findByText("This link is incomplete.")).toBeInTheDocument();
});
