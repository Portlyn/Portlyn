import { expect, it } from "vitest";

import { wayPayload } from "./way-field";

it("sends the chosen way in", () => {
  expect(wayPayload("")).toEqual({});
  expect(wayPayload("link")).toEqual({ shared_link: true });
  expect(wayPayload("7")).toEqual({ service_key_id: 7 });
});
