import { useContext, useEffect, useEffectEvent, useRef, useState, type ReactNode } from "react";
import { entryNamePattern, valueTypes, type EntryEdit, type Output, type Parameter, type Problem } from "../../workflow";
import { ArrowDownIcon, ArrowUpIcon, ChevronIcon, TrashIcon } from "../Icons";
import type { ExprContext } from "../../expressions";
import type { PropertiesProps } from "./types";
import { Check, Field, inputClass, ProblemList, problemsAt, ReadOnly, Section, TextInput } from "./controls";
import { ExpressionField } from "./ExpressionField";
import { keyHint } from "../../shortcuts";

type Entry = Parameter | Output;

/** What a list of entries shows of each entry and how it finds its problems. */
export interface EntryListSpec<T> {
  /** The key of the list in edits and in data-field, e.g. "parameters" or "with". */
  list: EntryEdit["list"];
  title: string;
  noun: string;
  items: T[];
  nameOf: (item: T) => string;
  /** The value shown in the closed row and the line below the name (type, required …). */
  valueOf: (item: T) => string;
  subOf: (item: T) => string;
  /** The YAML path of an entry, e.g. "$.parameters[0]" or "$.with.source". */
  pathOf: (item: T, index: number) => string;
  /** The name of a new entry, e.g. PARAM_1. */
  newName: (taken: Set<string>) => string;
  /** The fields of an opened entry. */
  form: (item: T, index: number, row: EntryRowContext) => ReactNode;
}

/** What the form of an opened entry gets from its row. */
export interface EntryRowContext {
  /** The YAML path of the entry and the data-field key of one of its fields. */
  base: string;
  key: (field: string) => string;
  /** Problems of one field, including those of the entry that name it as missing. */
  at: (field: string) => Problem[];
  set: (field: string, value: EntryEdit["value"]) => void;
  /** The name field with its checks; help: what renaming does not change. */
  name: (help: string) => ReactNode;
}

/**
 * The parameters (workflows and pipelines) or outputs (workflows) as rows; a click opens
 * a row as a form (mockup design/mockups/e7c-parameters.html). "+ Add" appends an entry
 * whose name is selected for typing, ↑/↓ change the order, Delete removes it (with Undo).
 */
export function EntrySection(props: PropertiesProps & { list: "parameters" | "outputs"; ctx: ExprContext; defaultOpen?: boolean }) {
  const { list, workflow } = props;
  const params = list === "parameters";
  const spec: EntryListSpec<Entry> = {
    list,
    title: params ? "Parameters" : "Outputs",
    noun: params ? "parameter" : "output",
    items: (params ? workflow.parameters : workflow.outputs) ?? [],
    nameOf: (e) => e.name,
    valueOf: (e) => (params ? ((e as Parameter).default ?? "") : ((e as Output).value ?? "")),
    subOf: (e) => (e.type ?? "string") + (params ? ` · ${(e as Parameter).required ? "required" : "optional"}` : ""),
    pathOf: (_, i) => `$.${list}[${i}]`,
    newName: (taken) => nextName(params ? "PARAM" : "OUTPUT", taken),
    form: (item, _, row) => <EntryForm list={list} item={item} row={row} ctx={props.ctx} />,
  };
  return <EntryList spec={spec} problems={props.problems} focus={props.focus} onEntry={props.onEntry} defaultOpen={props.defaultOpen} />;
}

/** The first name base_1, base_2 … that is not taken. */
export function nextName(base: string, taken: Set<string>): string {
  let n = 1;
  while (taken.has(`${base}_${n}`)) n++;
  return `${base}_${n}`;
}

/** A section with a list of named entries as rows that open as a form (E7c; fields of a composite action, E44b2b1). */
export function EntryList<T>(props: {
  spec: EntryListSpec<T>;
  problems: Problem[];
  focus?: PropertiesProps["focus"];
  onEntry?: (edit: EntryEdit) => void;
  defaultOpen?: boolean;
}) {
  const { spec, problems, focus, onEntry } = props;
  const { list, items } = spec;
  const readOnly = useContext(ReadOnly);
  const [open, setOpen] = useState<number | null>(null);
  const [added, setAdded] = useState<number | null>(null);
  // A problem or field to show opens its row (and the section).
  const target = focus?.key.match(new RegExp(`^${list}\\[(\\d+)\\]`));
  const reveal = target ? focus!.seq : 0;
  const openTarget = useEffectEvent(() => {
    if (target) setOpen(Number(target[1]));
  });
  useEffect(() => openTarget(), [reveal]);
  const add = () => {
    onEntry?.({ list, op: "add", name: spec.newName(new Set(items.map(spec.nameOf))) });
    setOpen(items.length);
    setAdded(items.length);
  };
  const paths = items.map(spec.pathOf);
  const ownOf = (path: string) => (p: Problem) => p.path === path || !!p.path?.startsWith(path + ".") || !!p.path?.startsWith(path + "[");
  const own = (p: Problem) => paths.some((path) => ownOf(path)(p));
  return (
    <Section title={spec.title} summary={String(items.length)} defaultOpen={props.defaultOpen} reveal={reveal}>
      <div data-field={list}>
        {items.length > 0 && (
          <div role="list" aria-label={spec.title} className="mx-4 mb-2 rounded-md border border-border">
            {items.map((item, i) => (
              <EntryRow
                key={i}
                spec={spec}
                index={i}
                item={item}
                open={open === i}
                selectName={added === i}
                taken={new Set(items.filter((_, j) => j !== i).map(spec.nameOf))}
                problems={problems.filter(ownOf(paths[i]))}
                onToggle={() => {
                  setOpen(open === i ? null : i);
                  setAdded(null);
                }}
                onEntry={(e) => {
                  if (e.op === "delete") setOpen(null);
                  if (e.op === "move") setOpen(i + (e.by ?? 0));
                  setAdded(null);
                  onEntry?.(e);
                }}
              />
            ))}
          </div>
        )}
        <ProblemList problems={problemsAt(problems, "$", list).filter((p) => !own(p))} />
        {onEntry && !readOnly && (
          <button
            type="button"
            onClick={add}
            className="mx-4 mb-3 cursor-pointer border-0 bg-transparent p-0 text-xs font-medium text-primary"
          >
            + Add {spec.noun}
          </button>
        )}
      </div>
    </Section>
  );
}

/** One entry as a row with name, value and type; opened, its fields as a form below. */
function EntryRow<T>(props: {
  spec: EntryListSpec<T>;
  index: number;
  item: T;
  open: boolean;
  /** The entry was just added: its name is selected for typing. */
  selectName: boolean;
  taken: Set<string>;
  problems: Problem[];
  onToggle: () => void;
  onEntry: (e: EntryEdit) => void;
}) {
  const { spec, index, item, problems } = props;
  const { list } = spec;
  const count = spec.items.length;
  const readOnly = useContext(ReadOnly);
  const name = spec.nameOf(item);
  const base = spec.pathOf(item, index);
  const key = (f: string) => `${list}[${index}].${f}`;
  // Problems of the entry itself name the missing field, e.g. 'missing required field "value"'.
  const missing = (p: Problem) => (p.path === base ? p.message.match(/missing required field "(\w+)"/)?.[1] : undefined);
  const at = (f: string) => [...problems.filter((p) => missing(p) === f && f !== "name"), ...problemsAt(problems, base, f)];
  const set = (field: string, value: EntryEdit["value"]) => props.onEntry({ list, op: "set", index, field, value });
  const value = spec.valueOf(item);
  const hasError = problems.some((p) => p.severity === "error");
  const row: EntryRowContext = {
    base,
    key,
    at,
    set,
    name: (help) => (
      <EntryName
        fieldKey={key("name")}
        name={name}
        taken={props.taken}
        select={props.selectName}
        help={help}
        problems={[...problems.filter((p) => p.path === base && (missing(p) ?? "name") === "name"), ...problemsAt(problems, base, "name")]}
        onRename={(to) => set("name", to)}
      />
    ),
  };
  // An opened row is scrolled into view (decision for mockup E7c).
  const el = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (props.open) el.current?.scrollIntoView?.({ block: "nearest" });
  }, [props.open]);
  return (
    <div ref={el} role="listitem" data-testid={`${list}-${index}`} className={"border-b border-border last:border-b-0" + (props.open ? " bg-accent/40" : "")}>
      <button
        type="button"
        aria-expanded={props.open}
        onClick={props.onToggle}
        className={
          "grid w-full cursor-pointer grid-cols-[12px_1fr_auto] items-center gap-x-2 border-0 bg-transparent py-1.5 pr-2.5 pl-2 text-left text-xs" +
          (props.open ? " border-b border-border" : "")
        }
      >
        <ChevronIcon open={props.open} width={12} height={12} className="text-muted-foreground" />
        <b className={"truncate font-mono" + (hasError ? " text-destructive" : "")}>{name || "(no name)"}</b>
        <span className="max-w-30 truncate font-mono">
          {hasError && <span className="font-bold text-destructive">✖ </span>}
          {value}
        </span>
        <small className="col-start-2 col-end-4 font-mono text-2xs text-muted-foreground">{spec.subOf(item)}</small>
      </button>
      {props.open && (
        <div className="bg-background pt-2.5">
          {spec.form(item, index, row)}
          <div className={readOnly ? "hidden" : "flex items-center gap-1 px-4 pb-2.5"}>
            <SmallIconButton title="Move up" disabled={index === 0} onClick={() => props.onEntry({ list, op: "move", index, by: -1 })}>
              <ArrowUpIcon width={14} height={14} />
            </SmallIconButton>
            <SmallIconButton title="Move down" disabled={index === count - 1} onClick={() => props.onEntry({ list, op: "move", index, by: 1 })}>
              <ArrowDownIcon width={14} height={14} />
            </SmallIconButton>
            <button
              type="button"
              title={`Delete (Undo with ${keyHint("undo")})`}
              onClick={() => props.onEntry({ list, op: "delete", index })}
              className="ml-auto inline-flex h-6.5 cursor-pointer items-center gap-1.5 rounded-md border border-destructive bg-background px-2.5 text-xs font-medium text-destructive hover:bg-danger-soft"
            >
              <TrashIcon width={14} height={14} />
              Delete {spec.noun}
            </button>
          </div>
        </div>
      )}
    </div>
  );
}

/** The fields of a parameter or an output. */
function EntryForm(props: { list: "parameters" | "outputs"; item: Entry; row: EntryRowContext; ctx: ExprContext }) {
  const { list, item, row } = props;
  const { key, at, set } = row;
  const param = list === "parameters" ? (item as Parameter) : null;
  const output = list === "outputs" ? (item as Output) : null;
  return (
    <>
      {row.name("References to it (${…}, params.…) are not renamed")}
      <div className="grid grid-cols-2">
        <TypeField fieldKey={key("type")} types={valueTypes} value={item.type} problems={at("type")} onSet={(t) => set("type", t)} />
        {param && (
          <div className="pt-5.5">
            <Check
              fieldKey={key("required")}
              checked={param.required ?? false}
              label="Required"
              help="required"
              problems={at("required")}
              onChange={(on) => set("required", on)}
            />
          </div>
        )}
      </div>
      {param ? (
        <>
          <ExpressionField
            label="Default"
            fieldKey={key("default")}
            keyLabel="default"
            help={param.required ? "Not used while the parameter is required" : "Used when the run gives no value; may be an expression {{ … }}"}
            problems={at("default")}
            value={param.default ?? ""}
            placeholder="Empty: none"
            ctx={props.ctx}
            owner={item.name}
            onCommit={(v) => set("default", v || null)}
          />
          <ChipsField
            label="Allowed values"
            fieldKey={key("enum")}
            keyLabel="enum"
            help="Empty: any value. With values, the run dialog offers a selection"
            values={param.enum ?? []}
            problems={at("enum")}
            onChange={(values) => set("enum", values.length > 0 ? values : null)}
          />
        </>
      ) : (
        <ExpressionField
          label="Value"
          fieldKey={key("value")}
          keyLabel="value"
          required
          help="Evaluated when the workflow has succeeded; results.<id> are the results of the actions"
          problems={at("value")}
          value={output?.value ?? ""}
          placeholder="e.g. {{ results.combine.output }}"
          ctx={props.ctx}
          owner={item.name}
          onCommit={(v) => set("value", v)}
        />
      )}
      <DescriptionField fieldKey={key("description")} value={item.description} problems={at("description")} placeholder={param ? "Shown in the run dialog" : "Optional note"} onSet={(v) => set("description", v)} />
    </>
  );
}

/** The type of an entry as a selection; the first type is the default and is written as no type. */
export function TypeField(props: { fieldKey: string; types: string[]; value?: string; problems: Problem[]; onSet: (type: string | null) => void }) {
  const first = props.types[0];
  return (
    <Field label="Type" fieldKey={props.fieldKey} keyLabel="type" problems={props.problems}>
      {(p) => (
        <select
          id={p.id}
          value={props.value ?? first}
          aria-invalid={p.invalid}
          onChange={(e) => props.onSet(e.target.value === first ? null : e.target.value)}
          className={inputClass(p.invalid)}
        >
          {props.types.map((t) => (
            <option key={t} value={t}>
              {t}
            </option>
          ))}
        </select>
      )}
    </Field>
  );
}

/** The description of an entry; empty removes it. */
export function DescriptionField(props: { fieldKey: string; value?: string; problems: Problem[]; placeholder: string; onSet: (v: string | null) => void }) {
  return (
    <Field label="Description" fieldKey={props.fieldKey} keyLabel="description" problems={props.problems}>
      {(p) => <TextInput {...p} value={props.value ?? ""} placeholder={props.placeholder} onCommit={(v) => props.onSet(v || null)} />}
    </Field>
  );
}

/** A small square button with an icon only; its title is also its accessible name. */
function SmallIconButton(props: { title: string; disabled?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      title={props.title}
      aria-label={props.title}
      disabled={props.disabled}
      onClick={props.onClick}
      className="grid size-6.5 cursor-pointer place-items-center rounded-md border border-input bg-background text-foreground hover:bg-muted disabled:cursor-default disabled:opacity-50"
    >
      {props.children}
    </button>
  );
}

/** The name of a parameter or output: applied with Enter or when the field is left. */
function EntryName(props: {
  fieldKey: string;
  name: string;
  taken: Set<string>;
  /** Select the name, e.g. for a new entry. */
  select: boolean;
  help: string;
  problems: Problem[];
  onRename: (to: string) => void;
}) {
  const [text, setText] = useState(props.name);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => setText(props.name), [props.name]);
  useEffect(() => {
    if (props.select) {
      input.current?.focus();
      input.current?.select();
    }
  }, [props.select]);
  const error = !entryNamePattern.test(text)
    ? "Use letters, digits and _, not starting with a digit"
    : text !== props.name && props.taken.has(text)
      ? `“${text}” is already used`
      : null;
  const commit = () => {
    if (error) setText(props.name);
    else if (text !== props.name) props.onRename(text);
  };
  return (
    <Field
      label="Name"
      fieldKey={props.fieldKey}
      keyLabel="name"
      required
      help={props.help}
      problems={props.problems}
      localError={text !== props.name ? error : null}
    >
      {(p) => (
        <input
          ref={input}
          id={p.id}
          value={text}
          aria-invalid={p.invalid}
          onChange={(e) => setText(e.target.value.trim())}
          onBlur={commit}
          onKeyDown={(e) => {
            if (e.key === "Enter") commit();
            if (e.key === "Escape") setText(props.name);
          }}
          className={inputClass(p.invalid, true)}
        />
      )}
    </Field>
  );
}

/** A list of short texts as chips: × removes one, Enter in the field adds one. */
export function ChipsField(props: {
  label: string;
  fieldKey: string;
  keyLabel: string;
  help: string;
  values: string[];
  problems: Problem[];
  onChange: (values: string[]) => void;
}) {
  const [text, setText] = useState("");
  // Changes go to the server, which answers with the new file; until then props.values is
  // the old list. The field keeps its own list until the server has confirmed it, so that
  // a value added before the answer does not overwrite the previous one.
  const [pending, setPending] = useState<string[] | null>(null);
  const confirmed = props.values.join("\u0000");
  useEffect(() => {
    setPending((p) => (p !== null && p.join("\u0000") === confirmed ? null : p));
  }, [confirmed]);
  const values = pending ?? props.values;
  const change = (next: string[]) => {
    setPending(next);
    props.onChange(next);
  };
  const add = () => {
    const v = text.trim();
    setText("");
    if (v !== "" && !values.includes(v)) change([...values, v]);
  };
  return (
    <Field label={props.label} fieldKey={props.fieldKey} keyLabel={props.keyLabel} help={props.help} problems={props.problems}>
      {(p) => (
        <div
          className={
            "flex min-h-7.5 flex-wrap items-center gap-1 rounded-md border bg-background px-1 py-0.75 " +
            (p.invalid ? "border-destructive" : "border-input")
          }
        >
          {values.map((v) => (
            <span key={v} className="inline-flex h-5.5 items-center gap-1 rounded-sm bg-secondary pr-0.5 pl-2 font-mono text-2xs text-secondary-foreground">
              {v}
              <button
                type="button"
                aria-label={`Remove ${v}`}
                onClick={() => change(values.filter((x) => x !== v))}
                className="grid size-4 cursor-pointer place-items-center rounded-sm border-0 bg-transparent text-muted-foreground hover:text-foreground"
              >
                ×
              </button>
            </span>
          ))}
          <input
            id={p.id}
            aria-labelledby={p.labelId}
            value={text}
            placeholder="+ Add value"
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") add();
            }}
            onBlur={add}
            className="min-w-20 flex-1 border-0 bg-transparent px-1 font-mono text-xs text-foreground outline-none placeholder:font-sans placeholder:text-muted-foreground"
          />
        </div>
      )}
    </Field>
  );
}
