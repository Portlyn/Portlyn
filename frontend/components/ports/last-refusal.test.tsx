import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { LastRefusal } from "@/components/ports/last-refusal";
import { limitsOf } from "@/lib/limits";

afterEach(cleanup);

it("explains the last refusal and changes the form", () => {
  const change = vi.fn();
  const refusal = { ip: "2001:db8::7", reason: "network_not_allowed", at: new Date().toISOString() };
  render(<LastRefusal refusal={refusal} limits={limitsOf({ ip_allowlist: ["192.0.2.0/24"] })} onChange={change} />);
  expect(screen.getByText("The address is not in the allowed networks")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Allow this address" }));
  expect(change).toHaveBeenCalledWith({ allowedIPs: ["192.0.2.0/24", "2001:db8::7"] });
});

it("shows nothing as long as everybody got in", () => {
  const { container } = render(<LastRefusal refusal={undefined} limits={limitsOf()} onChange={() => undefined} />);
  expect(container).toBeEmptyDOMElement();
});
