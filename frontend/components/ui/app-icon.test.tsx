import { render, waitFor } from "@testing-library/react";
import { expect, it } from "vitest";

import { AppIcon } from "@/components/ui/app-icon";

it("shows the logo of a known app once it is there", async () => {
  const { container } = render(
    <>
      <AppIcon hints={["Jellyfin"]} />
      <AppIcon hints={["something else"]} />
    </>
  );
  await waitFor(() => expect(container.querySelectorAll("svg")).toHaveLength(2));
  expect(container.querySelector("span path")?.getAttribute("d")).toBeTruthy();
  expect(container.querySelector("span")?.style.background).not.toBe("");
});
