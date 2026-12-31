export type KeyName = "Escape" | "Tab" | "ArrowLeft" | "ArrowUp" | "ArrowDown" | "ArrowRight";

const arrows: Partial<Record<KeyName, string>> = { ArrowUp: "A", ArrowDown: "B", ArrowRight: "C", ArrowLeft: "D" };

/** Full-screen programs ask for another form of the arrow keys. */
export function sequenceOf(key: KeyName, applicationMode: boolean, ctrl = false) {
  if (key === "Escape") return "\x1b";
  if (key === "Tab") return "\t";
  if (ctrl) return `\x1b[1;5${arrows[key]}`;
  return `${applicationMode ? "\x1bO" : "\x1b["}${arrows[key]}`;
}

export function withCtrl(text: string) {
  if (text === " ") return "\0";
  const code = text.toUpperCase().charCodeAt(0);
  return text.length === 1 && code >= 0x3f && code <= 0x5f ? String.fromCharCode(code === 0x3f ? 0x7f : code & 0x1f) : text;
}

const keysyms: Record<KeyName | "Backspace" | "Enter" | "Control", number> = {
  Escape: 0xff1b,
  Tab: 0xff09,
  ArrowLeft: 0xff51,
  ArrowUp: 0xff52,
  ArrowRight: 0xff53,
  ArrowDown: 0xff54,
  Backspace: 0xff08,
  Enter: 0xff0d,
  Control: 0xffe3
};

export function keysymOf(key: string) {
  if (key in keysyms) return keysyms[key as keyof typeof keysyms];
  if (key === "\n") return keysyms.Enter;
  const code = key.codePointAt(0) ?? 0;
  return code < 0x100 ? code : 0x01000000 | code;
}

/** What was typed on the keyboard of a phone, which only changes the text of a field. */
export function typedBetween(before: string, after: string) {
  let same = 0;
  while (same < before.length && before[same] === after[same]) same++;
  return [...Array<string>(before.length - same).fill("Backspace"), ...after.slice(same)];
}
