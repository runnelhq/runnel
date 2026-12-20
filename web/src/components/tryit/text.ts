import { plural } from "../../stepdata";
import type { TryResult } from "../../tryit";

/** The size of a result: "12 characters", "3 entries", "2 keys". */
export function typeText(r: TryResult): string {
  if (r.type === "text") return plural(r.size ?? 0, "character");
  if (r.type === "list") return plural(r.size ?? 0, "entry", "entries");
  if (r.type === "object") return plural(r.size ?? 0, "key");
  return "";
}

/** The line of a JSON.parse error ("… at position 42" or "(line 3 column 5)"). */
export function lineOfError(text: string): number | null {
  try {
    JSON.parse(text);
    return null;
  } catch (e) {
    const msg = e instanceof Error ? e.message : "";
    const l = /line (\d+)/.exec(msg);
    if (l) return Number(l[1]);
    const p = /position (\d+)/.exec(msg);
    return p ? text.slice(0, Number(p[1])).split("\n").length : null;
  }
}

/** For an error at a key the value lacks: the key ("…/name" → "name"); null when the server named no keys. */
export const missingKey = (err: NonNullable<TryResult["error"]>) => (err.empty && err.keys ? err.empty.slice(err.empty.lastIndexOf(".") + 1) : null);

/** The notes after the type of a value: its size, why it is a text, and what a link would do with it. */
export function valueNotes(r: TryResult, link: boolean): string {
  const ty = r.type ?? "null";
  const sentence = link ? (ty === "boolean" ? (r.value ? "the link would be followed" : "the link would not be followed") : "a condition must give true or false") : "";
  return [typeText(r), !r.keepsType && ty === "text" && !link ? "text around {{ }} makes the result a text" : "", sentence].filter(Boolean).join(" · ");
}

/** "(3 of 10 kept)" from the warning of the server for cut test data at path; empty without one. */
export const keptText = (warnings: TryResult["warnings"], path: string) => /\(\d+ of \d+ kept\)/.exec(warnings?.find((w) => w.path === path)?.message ?? "")?.[0] ?? "";
