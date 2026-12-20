import type { Schema } from "../../catalog";
import type { Problem } from "../../workflow";

/** The label of a field from its name: "maxRecords" → "Max records". */
export function fieldLabel(name: string): string {
  return name.charAt(0).toUpperCase() + name.slice(1).replace(/([a-z])([A-Z])/g, "$1 $2").toLowerCase();
}

/** The problems of a list: those of an entry are shown at it (E14b), the rest at the list. */
export function splitProblems(problems: Problem[], name: string) {
  const entryAt = (p: Problem) => p.path?.match(new RegExp(`\\.with\\.${name}\\[(\\d+)\\]`));
  const entryProblems = problems.flatMap((p) => {
    const m = entryAt(p);
    return m ? [{ index: Number(m[1]), message: p.message, warning: p.severity === "warning" }] : [];
  });
  return { entryProblems, listProblems: problems.filter((p) => !entryAt(p)) };
}

/** The placeholder of a field: its default, else its first example. */
export function placeholderOf(s: Schema): string | undefined {
  const example = s.examples?.[0];
  if (s.default !== undefined) return `${String(s.default)} (default)`;
  return example !== undefined ? `e.g. ${String(example)}` : undefined;
}

/**
 * The value of a number field as entered: empty is null, ${…} and {{ … }} stay text, otherwise a number (whole for
 * integer) or the error to show.
 */
export function numberValue(v: string, integer: boolean): { value: string | number | null } | { error: string } {
  if (v === "") return { value: null };
  if (v.includes("${") || v.includes("{{")) return { value: v };
  const n = Number(v);
  if (v.trim() === "" || Number.isNaN(n) || (integer && !Number.isInteger(n))) return { error: integer ? "Enter a whole number" : "Enter a number" };
  return { value: n };
}

/** How SchemaField shows a field. */
export type FieldKind = "map" | "list" | "yaml" | "boolean" | "source" | "secret" | "connection" | "enum" | "script" | "text" | "number";

/**
 * How a field is shown, from its schema, its value and what the panel can change: a mapping, a list, a note to use
 * the YAML view, a check box, a choice (source, connection, enum), a secret, code, text with expressions or a number.
 */
export function fieldKind(s: Schema, value: unknown, can: { map: boolean; list: boolean; script: boolean; sources: boolean }): FieldKind {
  const empty = value === undefined || value === null;
  const text = empty || typeof value === "string";
  const scalar = text || ["number", "boolean"].includes(typeof value);
  const plainObject = !empty && typeof value === "object" && !Array.isArray(value);
  if (s.type === "object" && !s.properties && can.map && (empty || plainObject)) return "map";
  if (s.type === "array" && can.list && (empty || Array.isArray(value))) return "list";
  if (!scalar || s.type === "array" || s.type === "object") return "yaml";
  if (s.type === "boolean") return "boolean";
  if (s.format === "runnel-source" && can.sources) return "source";
  if (s.format === "runnel-secret" && s.type === "string" && text) return "secret";
  // A connection named with ${…} or {{ … }} stays a text field.
  if (s.format === "runnel-connection" && !/\$\{|\{\{/.test(String(value ?? ""))) return "connection";
  if (s.enum && s.enum.length > 0) return "enum";
  if (s.format === "runnel-script" && can.script && text) return "script";
  return s.type === "integer" || s.type === "number" ? "number" : "text";
}
