import type { RecordSchema } from "../../workflow";
import { errorFields } from "../../rules";
import { tip } from "../ui/Tooltip";

export function NoFields() {
  return (
    <p className="mx-4 mt-0 mb-3 text-2xs text-muted-foreground">The fields are shown once the transforms and links have no errors.</p>
  );
}

/** Error fields added on error links, shown dimmed. */

/**
 * A list of fields with their types; an open schema ends with a note on further fields.
 * Notes say where a field comes from, e.g. "city of clean-city" (mockup S56b).
 */
export function FieldList(props: { schema: RecordSchema; used?: Set<string>; meta?: boolean; notes?: Map<string, string> }) {
  const fields = props.schema.fields ?? [];
  return (
    <ul data-testid="fields" className="mx-4 mt-0 mb-3 list-none rounded-md border border-border p-0 text-xs">
      {fields.map((f) => {
        const used = props.used?.has(f.name);
        return (
          <li
            key={f.name}
            data-used={used || undefined}
            {...tip(used ? "Used in the configuration" : undefined)}
            className={
              "grid h-6.5 grid-cols-[1fr_auto_auto] items-center gap-2 border-b border-border px-2.5 last:border-b-0" +
              (used ? " bg-accent/60" : "")
            }
          >
            <span className={"truncate font-mono" + (props.meta && errorFields.has(f.name) ? " text-muted-foreground" : "")}>{f.name}</span>
            <span className="truncate text-2xs text-muted-foreground">{props.notes?.get(f.name)}</span>
            <span className="font-mono text-2xs text-muted-foreground">{f.type || "any"}</span>
          </li>
        );
      })}
      {props.schema.open && (
        <li className="flex h-6.5 items-center px-2.5 text-muted-foreground italic">
          {fields.length > 0 ? "and fields known only when the pipeline runs" : "fields known only when the pipeline runs"}
        </li>
      )}
      {!props.schema.open && fields.length === 0 && <li className="flex h-6.5 items-center px-2.5 text-muted-foreground italic">no fields</li>}
    </ul>
  );
}
