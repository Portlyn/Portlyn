import { describe, expect, it } from "vitest";

import { keysymOf, sequenceOf, typedBetween, withCtrl } from "./keys";

describe("keys", () => {
  it("sends the arrows in the form the program asked for", () => {
    expect(sequenceOf("ArrowUp", false)).toBe("\x1b[A");
    expect(sequenceOf("ArrowUp", true)).toBe("\x1bOA");
    expect(sequenceOf("ArrowLeft", true, true)).toBe("\x1b[1;5D");
  });

  it("turns the next letter into a control character", () => {
    expect(withCtrl("c")).toBe("\x03");
    expect(withCtrl("[")).toBe("\x1b");
    expect(withCtrl(" ")).toBe("\0");
    expect(withCtrl("7")).toBe("7");
    expect(withCtrl("pasted")).toBe("pasted");
  });

  it("names characters the way VNC does", () => {
    expect(keysymOf("a")).toBe(0x61);
    expect(keysymOf("\n")).toBe(0xff0d);
    expect(keysymOf("€")).toBe(0x010020ac);
  });

  it("finds out what a phone keyboard did", () => {
    expect(typedBetween("hel", "hello")).toEqual(["l", "o"]);
    expect(typedBetween("teh", "the")).toEqual(["Backspace", "Backspace", "h", "e"]);
    expect(typedBetween("ab", "a")).toEqual(["Backspace"]);
  });
});
