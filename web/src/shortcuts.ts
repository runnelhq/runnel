/**
 * The keyboard shortcuts of the editor in one list (mockup design/mockups/e29-shortcuts.html): it feeds the
 * overview (ShortcutsDialog), the tooltips of the buttons (keyHint) and the handling of the keys (matches),
 * so the three cannot drift apart.
 *
 * Keys are written for Windows and Linux: "+" joins the keys of one combination, each entry of keys is an
 * alternative. "Ctrl" also matches ⌘ on macOS. Arrows are written as ← → ↑ ↓.
 */

export type ShortcutGroup =
  | "General"
  | "Files and tabs"
  | "Layout"
  | "Canvas"
  | "Palette and reference"
  | "Expressions"
  | "Lists"
  | "Dialogs and menus";

export interface Shortcut {
  label: string;
  group: ShortcutGroup;
  /** Alternatives, e.g. ["Ctrl+Y", "Ctrl+Shift+Z"]. */
  keys: string[];
  /** Alternatives shown on macOS, if they differ (decision for mockup E29: redo only ⌘⇧Z). */
  macKeys?: string[];
  /** Where the shortcut works, if not everywhere. */
  where?: string;
  /** Only shown in the overview: the keys are handled elsewhere (CodeMirror, React Flow, the browser). */
  display?: string[];
}

export const shortcuts = {
  save: { label: "Save", group: "General", keys: ["Ctrl+S"] },
  undo: { label: "Undo", group: "General", keys: ["Ctrl+Z"] },
  redo: { label: "Redo", group: "General", keys: ["Ctrl+Y", "Ctrl+Shift+Z"], macKeys: ["Ctrl+Shift+Z"] },
  helpSearch: { label: "Search help", group: "General", keys: ["Ctrl+K"], where: "while the help is shown" },
  help: { label: "Help for the selection", group: "General", keys: ["F1"] },
  shortcuts: { label: "Keyboard shortcuts", group: "General", keys: ["?", "Ctrl+/"] },

  quickOpen: { label: "Quick open", group: "Files and tabs", keys: ["Ctrl+P"] },
  searchProject: { label: "Search in project", group: "Files and tabs", keys: ["Ctrl+Shift+F"] },
  nextMatch: { label: "Next / previous match", group: "Files and tabs", keys: ["F4", "Shift+F4"], where: "after a search in the project" },
  searchOptions: {
    label: "Match case / whole word / regular expression",
    group: "Files and tabs",
    keys: ["Alt+C", "Alt+W", "Alt+R"],
    where: "in the search of the project",
  },
  openFiles: { label: "List of open files", group: "Files and tabs", keys: ["Ctrl+Shift+L"] },
  moveTab: { label: "Move tab left / right", group: "Files and tabs", keys: ["Alt+Shift+←", "Alt+Shift+→"] },
  rename: { label: "Rename", group: "Files and tabs", keys: ["F2"], where: "in the explorer" },

  toggleSidebar: { label: "Show / hide sidebar", group: "Layout", keys: ["Ctrl+B"] },
  toggleBottom: { label: "Show / hide panel below the canvas", group: "Layout", keys: ["Ctrl+J"] },
  toggleProperties: { label: "Show / hide properties", group: "Layout", keys: ["Ctrl+Shift+B"] },
  maximize: { label: "Maximize canvas / restore panels", group: "Layout", keys: ["Ctrl+Shift+Enter"], where: "also: double-click on a file tab" },
  resize: {
    label: "Resize panel",
    group: "Layout",
    keys: [],
    display: ["← →", "↑ ↓"],
    where: "on a resize handle; with Shift in larger steps",
  },
  resizeEnds: { label: "Smallest / largest size", group: "Layout", keys: [], display: ["Home", "End"], where: "on a resize handle" },

  run: { label: "Run", group: "Canvas", keys: ["F5"] },
  runDialog: { label: "Run with other values…", group: "Canvas", keys: ["Shift+F5"] },
  cancelRun: { label: "Stop run", group: "Canvas", keys: ["Ctrl+."] },
  // Ctrl+V comes as a paste event of the browser, not as a key.
  clipboard: { label: "Copy / cut / paste steps", group: "Canvas", keys: ["Ctrl+C", "Ctrl+X"], display: ["Ctrl+C", "Ctrl+X", "Ctrl+V"] },
  addNote: { label: "Add note", group: "Canvas", keys: ["N"] },
  delete: { label: "Delete selection", group: "Canvas", keys: [], display: ["Del"] },
  openDefinition: { label: "Open definition of a composite action", group: "Canvas", keys: ["F12"], where: "also: double-click on the step" },
  linkKind: {
    label: "Link kind: data / error / info",
    group: "Canvas",
    keys: [],
    display: ["D", "E", "I"],
    where: "in the menu of a pipeline link",
  },

  focusSearch: { label: "Focus search", group: "Palette and reference", keys: ["/"] },

  expressionEditor: { label: "Open larger editor", group: "Expressions", keys: ["Ctrl+Shift+E"], where: "in an expression field" },
  apply: { label: "Apply", group: "Expressions", keys: ["Ctrl+Enter"], where: "in the expression editor" },
  tryIt: { label: "Try it", group: "Expressions", keys: ["F5"], where: "in the expression editor" },

  moveEntry: { label: "Move entry up / down", group: "Lists", keys: ["Alt+↑", "Alt+↓"], where: "parameters, fields, outputs" },

  close: { label: "Close", group: "Dialogs and menus", keys: [], display: ["Esc"] },
  choose: { label: "Choose and confirm", group: "Dialogs and menus", keys: [], display: ["↑ ↓", "Enter"] },
} satisfies Record<string, Shortcut>;

export type ShortcutId = keyof typeof shortcuts;

export const groups: ShortcutGroup[] = [
  "General",
  "Files and tabs",
  "Layout",
  "Canvas",
  "Palette and reference",
  "Expressions",
  "Lists",
  "Dialogs and menus",
];

/** True on macOS (and iOS): the overview and the tooltips show ⌘ ⇧ ⌥. */
export const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent);

const arrows: Record<string, string> = { "←": "ArrowLeft", "→": "ArrowRight", "↑": "ArrowUp", "↓": "ArrowDown" };

/** Splits "Ctrl+Shift+E" into its keys; "Ctrl++" would be Ctrl and "+". */
export function chordKeys(chord: string): string[] {
  if (chord.length <= 1) return [chord];
  const parts = chord.split("+");
  if (parts.at(-1) === "") return [...parts.slice(0, -2), "+"];
  return parts;
}

/** The parts of a key event that the shortcuts look at; DOM and React events both have them. */
export type KeyInput = Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey"> & { code?: string };

/** Does the key event match one chord, e.g. "Ctrl+Shift+E", "Alt+↑", "?" or "F5"? */
export function matchesChord(e: KeyInput, chord: string): boolean {
  const keys = chordKeys(chord);
  const key = keys[keys.length - 1];
  const ctrl = keys.includes("Ctrl");
  const shift = keys.includes("Shift");
  const alt = keys.includes("Alt");
  if ((e.ctrlKey || e.metaKey) !== ctrl || e.altKey !== alt) return false;
  const want = arrows[key] ?? key;
  // Punctuation such as "?" or "/" needs Shift on many layouts (German: Shift+ß, Shift+7):
  // its Shift is not compared.
  const punctuation = want.length === 1 && want.toLowerCase() === want.toUpperCase();
  if (!punctuation && e.shiftKey !== shift) return false;
  if (want.length !== 1) return e.key === want;
  // With Alt, macOS gives another character (Alt+C is "ç"): the key on the keyboard counts.
  return e.key.toLowerCase() === want.toLowerCase() || (alt && /^[a-z]$/i.test(want) && e.code === `Key${want.toUpperCase()}`);
}

/** Does the key event match one of the keys of the shortcut? */
export function matches(e: KeyInput, id: ShortcutId): boolean {
  return (shortcuts[id] as Shortcut).keys.some((k) => matchesChord(e, k));
}

const macSymbols: Record<string, string> = { Ctrl: "⌘", Shift: "⇧", Alt: "⌥", Enter: "↩", Del: "⌫" };

/** The keys of one chord as shown, on macOS with the symbols of the Mac. */
export function shownKeys(chord: string, mac = isMac): string[] {
  const keys = chord.includes(" ") ? [chord] : chordKeys(chord);
  return mac ? keys.map((k) => macSymbols[k] ?? k) : keys;
}

/** The alternatives of a shortcut as shown in the overview. */
export function shownChords(s: Shortcut, mac = isMac): string[] {
  return s.display ?? (mac && s.macKeys ? s.macKeys : s.keys);
}

/** The keys of a shortcut for a tooltip, e.g. "Ctrl+S" or "⌘S" on macOS; by default the first alternative. */
export function keyHint(id: ShortcutId, mac = isMac, alternative = 0): string {
  const chord = shownChords(shortcuts[id] as Shortcut, mac)[alternative] ?? "";
  return shownKeys(chord, mac).join(mac ? "" : "+");
}

/** Is the user typing, e.g. in a text field or the YAML editor? */
export function typing(target: EventTarget | null): boolean {
  const t = target as HTMLElement | null;
  return !!t && (t.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName) || !!t.closest?.(".cm-editor"));
}
