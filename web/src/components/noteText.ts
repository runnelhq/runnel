import { useSyncExternalStore } from "react";

/** The text being typed in the panel for a note of the open file, so that the note on the canvas is a live preview (mockup E41, state edit). */
let typed: { index: number; text: string } | null = null;
const listeners = new Set<() => void>();

export function setTypedNote(next: { index: number; text: string } | null) {
  if (typed?.index === next?.index && typed?.text === next?.text) return;
  typed = next;
  for (const l of [...listeners]) l();
}

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => void listeners.delete(l);
};

/** The text to show for a note: what is being typed, or that of the file. */
export const useNoteText = (index: number, text: string) => useSyncExternalStore(subscribe, () => (typed?.index === index ? typed.text : text));
