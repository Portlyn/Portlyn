import { render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import InvitePage from "@/app/(auth)/invite/page";
import { ApiError } from "@/lib/api";
import { defaultAuthUI } from "@/lib/auth-ui";

vi.mock("@/components/auth/use-auth-config", () => ({ useAuthConfig: () => ({ ui: defaultAuthUI, providers: [] }) }));
vi.mock("@/lib/people", () => ({ openInvitation: () => Promise.reject(new ApiError("invalid or missing fields: token", 400, "validation_error")) }));

it("says that a link was cut off", async () => {
  window.location.hash = "#cut";
  render(<InvitePage />);
  expect(await screen.findByText("This link is incomplete.")).toBeInTheDocument();
});
