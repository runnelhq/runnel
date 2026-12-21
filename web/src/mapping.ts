import { blocksOf } from "./files";
import type { Action, RecordSchema } from "./workflow";

/** The transform that runs another pipeline as part of a pipeline: a mapping (ADR 0021). */
export const mappingType = "core.run-pipeline";

/** The name of the pipeline a mapping runs; null when none is given or it has ${…} or {{ … }}. */
export function mappedName(action: Action | undefined): string | null {
  const name = action?.type === mappingType ? action.with?.pipeline : undefined;
  return typeof name === "string" && name !== "" && !name.includes("${") && !name.includes("{{") ? name : null;
}

/** The file of the pipeline a mapping runs, among the files of the project; null if it is not found. */
export function mappedFile(action: Action | undefined, files: Iterable<string>): string | null {
  const name = mappedName(action);
  return name ? (blocksOf(files, "pipeline").find((b) => b.name === name)?.path ?? null) : null;
}

/** The entries of input or output of a mapping: name → as. */
export function renamesOf(value: unknown): { name: string; as: string }[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((v) => {
    const o = v !== null && typeof v === "object" ? (v as Record<string, unknown>) : {};
    return typeof o.name === "string" && typeof o.as === "string" ? [{ name: o.name, as: o.as }] : [];
  });
}

/**
 * Where each outgoing field of a mapping comes from (mockup S56b, "Outgoing fields"):
 * "city of clean-city" for a field renamed under output, "from clean-city" for one that
 * the pipeline adds, nothing for one that passes through.
 */
export function outgoingOrigins(
  output: RecordSchema,
  input: RecordSchema | undefined,
  renames: { name: string; as: string }[],
  pipeline: string,
): Map<string, string> {
  const incoming = new Set((input?.fields ?? []).map((f) => f.name));
  const from = new Map(renames.map((r) => [r.as, r.name]));
  const out = new Map<string, string>();
  for (const f of output.fields ?? []) {
    const renamed = from.get(f.name);
    if (renamed !== undefined) out.set(f.name, `${renamed} of ${pipeline}`);
    else if (!incoming.has(f.name)) out.set(f.name, `from ${pipeline}`);
  }
  return out;
}
