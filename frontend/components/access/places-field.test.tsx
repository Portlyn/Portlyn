import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { afterEach, expect, it, vi } from "vitest";

import { PlacesField } from "@/components/access/places-field";
import { Form } from "@/components/ui/field";
import type { NamedNetwork } from "@/lib/types";

const known = {
  networks: [{ id: 3, name: "Home" }] as NamedNetwork[],
  names: { networks: new Map([[3, "Home"]]), operators: new Map<number, string>() }
};
let values: string[];
const submitted = vi.fn();

function Host({ start, everywhere }: { start: string[]; everywhere?: boolean }) {
  const [current, setCurrent] = useState(start);
  values = current;
  return (
    <Form onSubmit={submitted}>
      <PlacesField label="From" placeholder="Everywhere" values={current} onChange={setCurrent} known={known} everywhere={everywhere} />
      <button type="submit">Save</button>
    </Form>
  );
}

async function show(start: string[] = [], everywhere = true) {
  await act(async () => {
    render(<Host start={start} everywhere={everywhere} />);
  });
  return screen.getByRole("combobox");
}

const type = (input: HTMLElement, text: string) => act(async () => void fireEvent.input(input, { target: { value: text }, inputType: "insertText" }));

afterEach(() => {
  cleanup();
  submitted.mockClear();
  vi.unstubAllGlobals();
});

it("shows names instead of numbers", async () => {
  await show(["network:3", "country:DE", "10.0.0.0/8"]);
  for (const name of ["Home", "Germany", "10.0.0.0/8"]) {
    expect(screen.getByRole("button", { name: `Remove ${name}` })).toBeInTheDocument();
  }
});

it("offers networks and countries by name", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ items: [] }))));
  const input = await show();
  await act(async () => void fireEvent.click(input));
  await type(input, "hom");
  await act(async () => void fireEvent.click(screen.getByRole("option", { name: "Home" })));
  await type(input, "germany");
  await act(async () => void fireEvent.click(screen.getByRole("option", { name: "Germany (DE)" })));
  expect(values).toEqual(["network:3", "country:DE"]);
});

it("keeps a typed address when somebody clicks on Save right away", async () => {
  const input = await show([], false);
  await act(async () => void fireEvent.click(input));
  await type(input, "203.0.113.0/24");
  const save = screen.getByText("Save");
  await act(async () => {
    fireEvent.pointerDown(save);
    fireEvent.mouseDown(save);
  });
  await act(async () => {
    fireEvent.blur(input);
    fireEvent.pointerUp(save);
    fireEvent.mouseUp(save);
    fireEvent.click(save);
  });
  expect(values).toEqual(["203.0.113.0/24"]);
});

it("offers no countries for a list of addresses", async () => {
  const input = await show([], false);
  await act(async () => void fireEvent.click(input));
  await type(input, "germany");
  expect(screen.queryByRole("option")).toBeNull();
});

it("takes typed and pasted addresses", async () => {
  const input = await show();
  await type(input, "192.168.1.0/24, 2001:DB8::1");
  expect(values).toEqual(["192.168.1.0/24", "2001:db8::1"]);
  await type(input, "10.0.0.1");
  await act(async () => void fireEvent.blur(input));
  expect(values).toEqual(["192.168.1.0/24", "2001:db8::1", "10.0.0.1"]);
});

it("does not lose an entry that it cannot read", async () => {
  const input = await show([], false);
  await type(input, "Hoem");
  await act(async () => void fireEvent.blur(input));
  expect(screen.getByRole("alert")).toHaveTextContent("Hoem is not an address or a named network");
  fireEvent.click(screen.getByText("Save"));
  expect(submitted).not.toHaveBeenCalled();
  await type(input, "");
  await act(async () => void fireEvent.blur(input));
  fireEvent.click(screen.getByText("Save"));
  expect(submitted).toHaveBeenCalledOnce();
});

it("keeps the entries when somebody presses Escape", async () => {
  const input = await show(["network:3"]);
  await act(async () => void fireEvent.keyDown(input, { key: "Escape" }));
  expect(values).toEqual(["network:3"]);
});
