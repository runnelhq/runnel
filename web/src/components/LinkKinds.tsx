import type { LinkKind } from "../workflow";

// Kinds, symbols and colours of links, without React Flow: also used outside the canvas
// (properties panel, link results), which is loaded on demand.

/**
 * Kinds that can be chosen in the link menu: conditions of workflow links (expressions
 * are written in the properties panel), types of pipeline links.
 */
export type SettableKind = "success" | "failure" | "always" | "data" | "error" | "info";

/** Symbols of the kinds; data links have none (decision for mockup S25a). */
export const linkSymbols: Record<LinkKind, string> = { success: "✔", failure: "✖", always: "∞", expression: "ƒ", data: "", error: "✖", info: "i" };
export const linkColors: Record<LinkKind, string> = {
  success: "var(--link-success)",
  failure: "var(--link-failure)",
  always: "var(--link-always)",
  expression: "var(--link-expression)",
  data: "var(--link-always)",
  error: "var(--link-failure)",
  // Info links keep the colour of data links; line form and symbol tell them apart (mockup S23b).
  info: "var(--link-always)",
};

/** ⊘ in the sans font (the mono font draws it too small), followed by a value. */
export function OutcomeSign(props: { value?: string }) {
  return (
    <>
      <b className="font-sans text-2xs">⊘</b>
      {props.value}
    </>
  );
}
