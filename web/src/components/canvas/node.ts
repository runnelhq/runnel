import { idPattern, type Problem } from "../../workflow";

/** The worst severity of the problems of a node, or null. */
export const severityRank = (ps: Problem[]) =>
  ps.some((p) => p.severity === "error") ? "error" : ps.length > 0 ? "warning" : null;

/** Run status: bar colour, symbol (design/README.md 3.2, 6.1); its colour is readable in light and dark (3.4). */
export const runLook: Record<string, { bar: string; marker: string; symbol: string; label: string }> = {
  running: { bar: "bg-status-running", marker: "bg-status-running text-background", symbol: "", label: "Running" },
  waiting: { bar: "bg-status-waiting", marker: "bg-status-waiting text-background", symbol: "⧗", label: "Waiting for further incoming links" },
  succeeded: { bar: "bg-status-success", marker: "bg-status-success text-background", symbol: "✔", label: "Succeeded" },
  failed: { bar: "bg-status-failed", marker: "bg-status-failed text-background", symbol: "✖", label: "Failed" },
  cancelled: { bar: "bg-status-skipped", marker: "bg-status-skipped text-tiefe-0", symbol: "■", label: "Cancelled" },
  skipped: { bar: "", marker: "bg-status-skipped text-tiefe-0", symbol: "–", label: "Skipped" },
};

/** Distance between a node and the popover with its problems. */
export const popoverOffset = 12;

/**
 * The room for the popover with the problems of a node (top and height of the node on the screen, height of the
 * canvas): positive the room below, negative the room above when there is more room there.
 */
export function popoverSpace(top: number, height: number, canvas: number): number {
  const above = top - popoverOffset - 8;
  const below = canvas - (top + height) - popoverOffset - 8;
  return Math.round(below >= above ? Math.max(below, 0) : -Math.max(above, 0));
}

/** Why a new id cannot be used, or null. */
export function renameError(value: string, id: string, taken: Set<string>): string | null {
  return !idPattern.test(value) ? "Use letters, digits, - and _, starting with a letter" : value !== id && taken.has(value) ? `“${value}” is already used` : null;
}
