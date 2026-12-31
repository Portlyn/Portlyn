import { expect, it } from "vitest";

import { keyExamples, keyScope } from "./service-keys";
import type { Service } from "./types";

const service = { hostname: "photos.example.com", path: "/" } as Service;

it("says in a few words what a key may do", () => {
  expect(keyScope({ methods: [], paths: [] })).toBe("Everything");
  expect(keyScope({ methods: ["GET", "HEAD"], paths: ["/api"] })).toBe("Only read, /api");
  expect(keyScope({ methods: ["POST"], paths: ["/a", "/b", "/c"] })).toBe("POST, 3 paths");
});

it("shows lines for an address that the key opens", () => {
  const key = "plyk_1_x";
  expect(keyExamples(service, { key, paths: [], in_address: false })).toEqual({
    header: "X-Portlyn-Key: plyk_1_x",
    curl: 'curl -H "X-Portlyn-Key: plyk_1_x" "http://photos.example.com:3000/"',
    address: null
  });
  expect(keyExamples(service, { key, paths: ["/api/*/x", "/feed/$"], in_address: true }).address).toBe(
    "http://photos.example.com:3000/feed?portlyn_key=plyk_1_x"
  );
  expect(keyExamples({ ...service, hostname: "*.lab.example.com" }, { key, paths: [], in_address: false }).curl).toContain("//app.lab.example.com");
});
