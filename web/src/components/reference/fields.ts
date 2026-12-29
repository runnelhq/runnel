import type { Schema } from "../../catalog";
import type { ExprDoc } from "../../expressions";
import { triggerTypes, type ReferenceKind } from "../../reference";

export interface Field {
  key: string;
  parent: string;
  schema: Schema;
  required: boolean;
  /** A field of an expression, e.g. trigger.run.status (S74d): its type, nothing to insert. */
  exprType?: string;
}

/** The name of the group of the fields of the file itself. */
export const groupName: Record<ReferenceKind, string> = {
  trigger: "All triggers",
  project: "project.yaml",
  connection: "Connection",
  environment: "Environment",
  test: "Test",
};

/** A group of fields in "Fields": closed for the other types of triggers, with a note for trigger.run. */
export interface FieldGroup {
  name: string;
  fields: Field[];
  closed?: boolean;
  note?: string;
}

/** What the groups of a file depend on. */
export interface GroupInput {
  schema: Schema | null | undefined;
  kind: ReferenceKind;
  /** The type of a trigger or connection, "" if none. */
  triggerType: string;
  connectionType: string;
  query: string;
  /** The group of the other types of triggers is open. */
  others: boolean;
  /** The fields the file has, by path. */
  lines: Map<string, number>;
  /** The roots of expressions (for trigger.run and trigger.mail). */
  roots: ExprDoc[];
}

/**
 * The fields of the schema by group: those of the file itself, those of its type under with: (variants of
 * triggers and connections) and, for triggers, the fields of the other types.
 */
function splitFields(input: GroupInput) {
  const { schema, kind, triggerType, connectionType } = input;
  const top: Field[] = [];
  const typed: Field[] = [];
  const other: Field[] = [];
  for (const [key, s] of Object.entries(schema?.properties ?? {})) {
    if (kind === "trigger" && key === "with") {
      const req = s.required ?? [];
      // The fields of the type: those of its variant (model.TriggerFields on the server).
      const own = s["x-runnel-variants"]?.[triggerType]?.properties ?? {};
      for (const [k, ws] of Object.entries(s.properties ?? {})) (k in own ? typed : other).push({ key: k, parent: "with", schema: ws, required: req.includes(k) });
      continue;
    }
    // with: of a connection: the fields of its type (x-runnel-variants).
    const variant = key === "with" ? s["x-runnel-variants"]?.[connectionType] : undefined;
    if (variant) {
      for (const [k, ws] of Object.entries(variant.properties ?? {})) typed.push({ key: k, parent: "with", schema: ws, required: variant.required?.includes(k) ?? false });
      continue;
    }
    top.push({ key, parent: "", schema: s, required: schema?.required?.includes(key) ?? false });
  }
  return { top, typed, other };
}

/** What trigger holds in the parameters of a trigger of this type (ADR 0035, 0037). */
const startedBy: Record<string, { name: string; what: string } | undefined> = {
  after: { name: "run", what: "The run that ended" },
  mail: { name: "mail", what: "The new mail" },
};

/** The groups of a trigger after those of all triggers: its type, auth.hmac, trigger.run or trigger.mail and the other types. */
function triggerGroups(input: GroupInput, typed: Field[], other: Field[], match: (f: Field) => boolean): FieldGroup[] {
  const { schema, triggerType, lines, roots } = input;
  const out: FieldGroup[] = [];
  if (triggerType) out.push({ name: `with: for ${triggerType}`, fields: typed.filter(match) });
  // The fields of a signature below auth (E24a), when the file has one.
  const hmac = schema?.properties?.with?.["x-runnel-variants"]?.[triggerType]?.properties?.auth?.properties?.hmac;
  if (hmac && lines.has("with.auth.hmac")) {
    const fields = Object.entries(hmac.properties ?? {}).map(([k, hs]) => ({ key: k, parent: "with.auth.hmac", schema: hs, required: hmac.required?.includes(k) ?? false }));
    out.push({ name: "auth.hmac", fields: fields.filter(match) });
  }
  // The fields of trigger.run or trigger.mail for {{ … }} in params (S74c, mockup S74d; S102b).
  const own = startedBy[triggerType];
  const data = own && roots.find((r) => r.name === "trigger")?.fields?.find((f) => f.name === own.name);
  if (own && data?.fields) {
    const fields = data.fields.map((d) => ({ key: d.name, parent: `trigger.${own.name}`, schema: { description: d.description }, required: false, exprType: d.type }));
    out.push({ name: `trigger.${own.name} in params`, note: `${own.what}; nil with Run of the trigger`, fields: fields.filter(match) });
  }
  const otherTypes = ((schema?.properties?.type?.enum as string[] | undefined) ?? triggerTypes).filter((t) => t !== triggerType);
  out.push({ name: `Other types: ${otherTypes.join(", ")}`, fields: other.filter(match), closed: !input.others && !input.query.trim() });
  return out;
}

/** The groups of "Fields" for a file, with the fields whose name or description contain the query. */
export function fieldGroups(input: GroupInput): FieldGroup[] {
  if (!input.schema?.properties) return [];
  const { top, typed, other } = splitFields(input);
  const q = input.query.trim().toLowerCase();
  const match = (f: Field) => !q || f.key.toLowerCase().includes(q) || (f.schema.description ?? "").toLowerCase().includes(q);
  const out: FieldGroup[] = [{ name: groupName[input.kind], fields: top.filter(match) }];
  if (input.kind === "trigger") out.push(...triggerGroups(input, typed, other, match));
  if (typed.length > 0 && input.kind === "connection") out.push({ name: `with: for ${input.connectionType}`, fields: typed.filter(match) });
  return out;
}
