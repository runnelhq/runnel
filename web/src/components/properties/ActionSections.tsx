import { useEffect, useState, type ReactNode } from "react";
import { idPattern, usedFields, type Action, type Problem, type TransformSchemas, type Workflow } from "../../workflow";
import { BookIcon, DetectIcon } from "../Icons";
import { Field, inputClass, ProblemList, Section } from "./controls";
import { FieldList, NoFields } from "./FieldList";

/** The help of the step is in its own panel (mockup E15c): one line to open it. */
export function OpenHelp(props: { onOpen: () => void }) {
  return (
    <div className="mt-2 border-t border-border">
      <h4 className="m-0 flex h-[34px] items-center gap-1.5 px-4 text-xs font-semibold">
        <BookIcon width={13} height={13} />
        Help
      </h4>
      <div className="mx-4 mb-3 flex items-center gap-2 rounded-md border border-dashed border-border px-2.5 py-2 text-2xs text-muted-foreground">
        Fields, output, errors, limits and an example
        <button
          type="button"
          onClick={props.onOpen}
          className="ml-auto inline-flex h-6 shrink-0 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2 text-2xs font-medium whitespace-nowrap text-foreground hover:bg-muted"
        >
          Open help <kbd className="font-mono text-[10px] opacity-75">F1</kbd>
        </button>
      </div>
    </div>
  );
}

/** The id of the action: renamed with Enter or when the field is left (like on the canvas). */
export function IdField(props: { id: string; taken: Set<string>; problems: Problem[]; onRename: (to: string) => void }) {
  const [text, setText] = useState(props.id);
  useEffect(() => setText(props.id), [props.id]);
  const error = !idPattern.test(text)
    ? "Use letters, digits, - and _, starting with a letter"
    : text !== props.id && props.taken.has(text)
      ? `“${text}” is already used`
      : null;
  const commit = () => {
    if (error) setText(props.id);
    else if (text !== props.id) props.onRename(text);
  };
  return (
    <Field label="ID" fieldKey="id" problems={props.problems} localError={error}>
      {(p) => (
        <input
          id={p.id}
          value={text}
          aria-invalid={p.invalid}
          onChange={(e) => setText(e.target.value.trim())}
          onBlur={commit}
          onKeyDown={(e) => {
            if (e.key === "Enter") commit();
            if (e.key === "Escape") setText(props.id);
          }}
          className={inputClass(p.invalid)}
        />
      )}
    </Field>
  );
}

/**
 * Where the lookup data of a transform comes from (mockup S23b): the transform at the other
 * end of its info link, or a red note that it has none; children are its fields, e.g. maxRecords.
 */
export function LookupData(props: { workflow: Workflow; action: Action; children: ReactNode }) {
  const link = (props.workflow.links ?? []).find((l) => l.to === props.action.id && l.type === "info");
  const symbol = "grid size-[18px] shrink-0 place-items-center rounded-full border-[1.5px] font-mono text-[10px] font-bold";
  return (
    <Section title="Lookup data">
      {link ? (
        <div data-testid="lookup-source" className="mx-4 mb-3 flex items-center gap-2 rounded-md border border-dotted border-link-always px-2.5 py-2 text-xs">
          <span className={symbol + " border-dotted border-link-always text-link-always"}>i</span>
          <span>
            from <b>{link.from}</b> · info link
            <small className="block text-2xs text-muted-foreground">Read completely before the first record of the data links is looked up</small>
          </span>
        </div>
      ) : (
        <div role="alert" data-testid="lookup-source" className="mx-4 mb-3 flex items-center gap-2 rounded-md border border-destructive bg-danger-soft px-2.5 py-2 text-xs text-destructive">
          <span className={symbol + " border-destructive"}>i</span>
          <span>
            <b>No info link</b>
            <small className="block text-2xs">Drag a link from the transform with the data to the top of {props.action.id}</small>
          </span>
        </div>
      )}
      {props.children}
    </Section>
  );
}

/** Fields of the incoming records of a transform (mockup S25a, state "canvas"); fields used in its configuration are marked. */
export function IncomingFields(props: { workflow: Workflow; action: Action; schemas?: Record<string, TransformSchemas> }) {
  const { workflow, action, schemas } = props;
  const links = (workflow.links ?? []).filter((l) => l.to === action.id);
  const from = [...new Set(links.filter((l) => l.type !== "info").map((l) => l.from))];
  const infoFrom = links.find((l) => l.type === "info")?.from;
  if (from.length === 0 && !infoFrom) return null;
  const input = schemas?.[action.id]?.input;
  const info = schemas?.[action.id]?.info;
  const used = usedFields(action.with);
  return (
    <Section title="Incoming fields" summary={input ? `from ${from.join(", ")}${input.open ? " · open" : ""}` : undefined}>
      {input ? (
        <>
          <FieldList schema={input} used={used} />
          {info && infoFrom && (
            // The lookup data apart from the records of the data links (mockup S23b).
            <>
              <p className="mx-4 mt-0 mb-1 text-2xs text-muted-foreground">
                Lookup data from <b>{infoFrom}</b> (info link)
              </p>
              <div data-testid="info-fields">
                <FieldList schema={info} used={used} />
              </div>
            </>
          )}
          <p className="mx-4 mt-0 mb-3 text-2xs text-muted-foreground">
            {input.open
              ? "Fields come from the transforms before. Not all of them are known before the pipeline runs, e.g. columns of a file read without fields:."
              : "Fields come from the transforms before; fields used in the configuration are marked."}
          </p>
        </>
      ) : (
        <NoFields />
      )}
    </Section>
  );
}

/**
 * The fields of an input transform (mockup S46): the list of "fields:" (name, type,
 * format) or a note that all columns are read as text, and "Detect fields…".
 */
export function FieldsSection(props: { value: unknown; problems: Problem[]; onDetect?: () => void }) {
  const list = Array.isArray(props.value) ? props.value : [];
  const fields = list.map((f) => {
    const o = f !== null && typeof f === "object" ? (f as Record<string, unknown>) : {};
    const text = (v: unknown) => (typeof v === "string" ? v : "");
    return { name: text(o.name), type: text(o.type) || "string", format: text(o.format) };
  });
  return (
    <Section title="Fields" summary={fields.length > 0 ? String(fields.length) : "none"}>
      <div data-field="with.fields">
        {fields.length > 0 ? (
          <ul data-testid="configured-fields" className="mx-4 mt-0 mb-3 list-none rounded-md border border-border p-0 text-xs">
            {fields.map((f, i) => (
              <li key={i} className="grid h-[26px] grid-cols-[1fr_64px_88px] items-center gap-2 border-b border-border px-2.5 last:border-b-0">
                <span className="truncate font-mono">{f.name}</span>
                <span className="font-mono text-[10px] text-muted-foreground">{f.type}</span>
                <span className="truncate text-right font-mono text-[10px] text-muted-foreground">{f.format}</span>
              </li>
            ))}
          </ul>
        ) : (
          <p className="mx-4 mt-0 mb-3 rounded-md bg-muted px-2.5 py-2 text-2xs text-muted-foreground">
            Without fields, all columns are read as text, and the fields are only known when the pipeline runs.
          </p>
        )}
        <ProblemList problems={props.problems} />
        {props.onDetect && (
          <div className="mx-4 mb-3">
            <button
              type="button"
              onClick={props.onDetect}
              className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2.5 text-xs font-medium hover:bg-muted"
            >
              <DetectIcon width={14} height={14} />
              Detect fields…
            </button>
            <p className="mt-1 mb-0 text-2xs text-muted-foreground">
              {fields.length > 0
                ? "Only the listed columns are read. Change single fields in the YAML view."
                : "Reads the first rows of the file and proposes names and types."}
            </p>
          </div>
        )}
      </div>
    </Section>
  );
}
