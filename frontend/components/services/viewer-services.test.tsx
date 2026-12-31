import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { ViewerServices } from "@/components/services/viewer-services";

const services = [
  { id: 1, name: "Photos", hostname: "photos.example.com", path: "/", effective_access_mode: "public" },
  { id: 2, name: "Wiki", hostname: "docs.example.com", path: "/wiki", effective_access_mode: "authenticated" },
  { id: 3, name: "Lab", hostname: "*.lab.example.com", path: "/", effective_access_mode: "authenticated" }
];

vi.mock("@/lib/api", () => ({ apiFetch: vi.fn(async () => services) }));

afterEach(cleanup);

it("opens every app at its own address", async () => {
  render(<ViewerServices />);

  const photos = await screen.findByRole("link", { name: "Photos" });
  expect(photos.getAttribute("href")).toBe("http://photos.example.com:3000");
  expect(photos.getAttribute("target")).toBe("_blank");
  expect(screen.getByRole("link", { name: "Wiki" }).getAttribute("href")).toBe("http://docs.example.com:3000/wiki");
  expect(screen.getByText("photos.example.com")).toBeInTheDocument();
  expect(screen.queryByRole("link", { name: "Lab" })).toBeNull();
});
