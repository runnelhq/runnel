import { describe, expect, it } from "vitest";
import { chordKeys, keyHint, matchesChord, shownKeys, type KeyInput } from "./shortcuts";

const key = (k: string, mods: Partial<KeyInput> = {}): KeyInput => ({ key: k, ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, ...mods });

describe("chordKeys", () => {
  it.each([
    ["Ctrl+Shift+E", ["Ctrl", "Shift", "E"]],
    ["Ctrl++", ["Ctrl", "+"]],
    ["+", ["+"]],
    ["F5", ["F5"]],
  ])("splits %s", (chord, keys) => {
    expect(chordKeys(chord)).toEqual(keys);
  });
});

describe("matchesChord", () => {
  it("compares Ctrl (or ⌘), Shift and Alt", () => {
    expect(matchesChord(key("e", { ctrlKey: true, shiftKey: true }), "Ctrl+Shift+E")).toBe(true);
    expect(matchesChord(key("e", { metaKey: true, shiftKey: true }), "Ctrl+Shift+E")).toBe(true);
    expect(matchesChord(key("e", { ctrlKey: true }), "Ctrl+Shift+E")).toBe(false);
    expect(matchesChord(key("e", { ctrlKey: true, shiftKey: true, altKey: true }), "Ctrl+Shift+E")).toBe(false);
  });

  it("ignores Shift for punctuation, as on a German keyboard", () => {
    expect(matchesChord(key("?", { shiftKey: true }), "?")).toBe(true);
    expect(matchesChord(key("/", { shiftKey: true }), "/")).toBe(true);
  });

  it("matches arrows and named keys", () => {
    expect(matchesChord(key("ArrowUp", { altKey: true }), "Alt+↑")).toBe(true);
    expect(matchesChord(key("F5"), "F5")).toBe(true);
    expect(matchesChord(key("F6"), "F5")).toBe(false);
  });

  it("takes the key on the keyboard for Alt on macOS", () => {
    expect(matchesChord(key("ç", { altKey: true, code: "KeyC" }), "Alt+C")).toBe(true);
    expect(matchesChord(key("ç", { code: "KeyC" }), "C")).toBe(false);
  });
});

describe("shown keys", () => {
  it("shows the symbols of the Mac", () => {
    expect(shownKeys("Ctrl+Shift+E", true)).toEqual(["⌘", "⇧", "E"]);
    expect(shownKeys("Ctrl+Shift+E", false)).toEqual(["Ctrl", "Shift", "E"]);
  });

  it("joins the keys of a hint", () => {
    expect(keyHint("save", false)).toBe("Ctrl+S");
    expect(keyHint("save", true)).toBe("⌘S");
  });
});
