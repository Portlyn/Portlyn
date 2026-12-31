// @vitest-environment node
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, resolve } from "node:path";
import { parseSync } from "vite";
import { describe, expect, it } from "vitest";

import { languages } from "@/lib/language";
import en from "@/locales/en.json";

const root = resolve(import.meta.dirname, "..");

function filesIn(path: string): string[] {
  const full = join(root, path);
  if (statSync(full).isFile()) return [full];
  return readdirSync(full, { recursive: true, encoding: "utf8" })
    .filter((name) => /\.tsx?$/.test(name) && !name.includes(".test."))
    .map((name) => join(full, name));
}

/** Everything people without admin rights get to see. New pages for visitors belong here. */
const visitorPages = [
  "app/(auth)",
  "app/(dashboard)/security",
  "app/terminal",
  "components/auth",
  "components/devices/config-dialog.tsx",
  "components/first-start",
  "components/home",
  "components/join",
  "components/security",
  "components/setup/setup.tsx",
  "components/setup/account-step.tsx",
  "components/setup/factor-step.tsx",
  "components/shell/plain-shell.tsx",
  "components/terminal",
  "components/ui/dialog.tsx",
  "components/ui/empty.tsx",
  "components/ui/field.tsx",
  "components/ui/notice.tsx",
  "components/ui/toast.tsx"
].flatMap(filesIn);

const keyNames = ["Escape", "Esc", "Tab", "Ctrl", "Ctrl Alt Del", "Control", "Backspace", "Enter"];
const names = new Set(["Portlyn", "MacBook", "Language of sign-in pages and emails", "Error", "noopener noreferrer", "Accept", ...keyNames]);
const readable = /^[A-Z][a-z]+( |$)|^[^/]*[a-z]{2,} [a-z]{2,}|^[A-Z].*[.!?]$/;

function fixedTexts(path: string) {
  const { program, errors } = parseSync(path, readFileSync(path, "utf8"));
  expect(errors).toEqual([]);
  const found: string[] = [];
  const visit = (node: unknown) => {
    if (!node || typeof node !== "object") return;
    const { type, value } = node as { type?: string; value?: unknown };
    if (type === "ImportDeclaration") return;
    if (type === "JSXText") {
      if (/\p{L}/u.test(String(value))) found.push(String(value).trim());
    } else if (type === "Literal" || type === "TemplateElement") {
      const text = type === "Literal" ? value : (value as { cooked: string }).cooked;
      if (typeof text === "string" && text !== "use client" && readable.test(text)) found.push(text);
    }
    Object.values(node).forEach(visit);
  };
  visit(program);
  return found.filter((text) => !names.has(text)).map((text) => `${path.slice(root.length)}: ${text}`);
}

describe("texts for visitors", () => {
  it("offers exactly the languages that have a file", () => {
    const files = readdirSync(join(root, "locales")).filter((name) => name.endsWith(".json"));
    expect(files.map((name) => name.replace(".json", "")).sort()).toEqual(Object.keys(languages).sort());
  });

  it("leaves no text on their pages untranslated", () => {
    expect(visitorPages.length).toBeGreaterThan(30);
    expect(visitorPages.flatMap(fixedTexts)).toEqual([]);
  });

  it("has no texts that nobody uses", () => {
    const sources = [filesIn("app"), filesIn("components"), filesIn("lib"), goFiles()].flat().map((path) => readFileSync(path, "utf8")).join("\n");
    const unused = Object.keys(en).filter((key) => !/^(error\.|page\.on[A-Z])/.test(key) && !sources.includes(`"${key}"`));
    expect(unused).toEqual([]);
  });
});

function goFiles() {
  const internal = resolve(root, "../internal");
  return readdirSync(internal, { recursive: true, encoding: "utf8" })
    .filter((name) => name.endsWith(".go") && !name.endsWith("_test.go"))
    .map((name) => join(internal, name));
}
