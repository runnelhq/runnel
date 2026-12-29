/** An entry of a Select. */
export interface Option {
  value: string;
  label: string;
  /** Behind the label, e.g. the folder and the type of a connection. */
  hint?: string;
  disabled?: boolean;
  /** Heading above the first entry of the group, e.g. Workflows; the entries of a group are together. */
  group?: string;
}

/** From this many entries on, the list has a search (mockup E55). */
export const searchFrom = 8;

/** The entries whose label, hint or group contain every word of the search. */
export function matching(options: Option[], query: string): Option[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return options.filter((o) => {
    const text = `${o.label} ${o.hint ?? ""} ${o.group ?? ""}`.toLowerCase();
    return words.every((w) => text.includes(w));
  });
}

/** The entry a key goes to from entry at (-1: none), without going round and past disabled ones; null for other keys. */
export function moveTo(key: string, options: Option[], at: number): number | null {
  const find = (from: number, step: number) => {
    for (let i = from; i >= 0 && i < options.length; i += step) if (!options[i].disabled) return i;
    return at;
  };
  switch (key) {
    case "ArrowDown":
      return find(at + 1, 1);
    case "ArrowUp":
      return at < 0 ? find(options.length - 1, -1) : find(at - 1, -1);
    case "Home":
      return find(0, 1);
    case "End":
      return find(options.length - 1, -1);
    default:
      return null;
  }
}

/**
 * The entry that typing goes to: the next one that starts with the typed text, round the
 * end. The same letter again goes on to the next entry with it. -1: none.
 */
export function typedTo(options: Option[], typed: string, at: number): number {
  const text = typed.toLowerCase();
  const repeated = text.length > 1 && [...text].every((c) => c === text[0]);
  const wanted = repeated ? text[0] : text;
  // A longer text may still mean the entry it is on.
  const from = repeated || text.length === 1 ? at + 1 : Math.max(at, 0);
  for (let i = 0; i < options.length; i++) {
    const k = (from + i) % options.length;
    if (!options[k].disabled && options[k].label.toLowerCase().startsWith(wanted)) return k;
  }
  return -1;
}
