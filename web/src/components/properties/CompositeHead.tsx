import { useEffect, useState } from "react";
import { categoryColor, categoryLabel } from "../../catalog";
import type { ExprContext } from "../../expressions";
import { fetchReferences, type Reference } from "../../files";
import { openFile } from "../../reference";
import {
  compositeFieldTypes,
  compositeFormats,
  compositeOutputTypes,
  type CompositeAction,
  type CompositeField,
  type CompositeOutput,
} from "../../workflow";
import { CompositeIcon } from "../Icons";
import { Check, Field, inputClass, problemsAt, Section, TextInput } from "./controls";
import { ChipsField, DescriptionField, EntryList, nextName, TypeField, type EntryListSpec, type EntryRowContext } from "./Entries";
import { ExpressionField } from "./ExpressionField";
import type { PropertiesProps } from "./types";

type NamedField = CompositeField & { name: string };
type NamedOutput = CompositeOutput & { name: string };

/** A value of the file as text in a field: numbers and true/false as written, lists and maps as JSON. */
const shown = (v: unknown) => (v === undefined || v === null ? "" : typeof v === "object" ? JSON.stringify(v) : String(v));

/** A typed text as the value of a field of that type: a number for integer and number, true/false for boolean. */
export function typedValue(text: string, type?: string): string | number | boolean {
  const t = text.trim();
  if ((type === "integer" || type === "number") && t !== "" && !Number.isNaN(Number(t))) return Number(t);
  if (type === "boolean" && (t === "true" || t === "false")) return t === "true";
  return text;
}

/**
 * The head of a composite action when nothing is selected (mockup design/mockups/e44-composite.html,
 * state "head"): how workflows see the block in the palette, the properties and the help.
 */
export function CompositeHead(props: PropertiesProps & { head: CompositeAction; ctx: ExprContext }) {
  const { head, problems, onSetWorkflow } = props;
  const [labelError, setLabelError] = useState<string | null>(null);
  const at = (field: string) => problemsAt(problems, "$", field);
  return (
    <div data-testid="composite-head">
      <div className="flex items-center gap-2.5 px-4 pt-3.5 pb-1.5">
        <span className="grid size-8 shrink-0 place-items-center rounded-md text-tiefe-0" style={{ background: categoryColor[head.category ?? ""] ?? categoryColor.general }}>
          <CompositeIcon />
        </span>
        <div className="min-w-0">
          <h3 className="m-0 text-base leading-tight font-semibold">Composite action</h3>
          <div className="truncate font-mono text-2xs text-muted-foreground">{props.plugin?.type ?? `project.${head.name}`}</div>
        </div>
      </div>
      <p className="mx-4 mt-0 mb-2 text-xs text-muted-foreground">
        Nothing selected – the head of the block: how workflows see it in the palette, the properties and the help.
      </p>
      <Field label="Label" fieldKey="label" required problems={at("label")} localError={labelError}>
        {(p) => (
          <TextInput
            {...p}
            value={head.label}
            onCommit={(v) => {
              setLabelError(v.trim() === "" ? "Enter a label; it is the name in the palette" : null);
              if (v.trim() !== "") onSetWorkflow("label", v);
            }}
          />
        )}
      </Field>
      <Field label="Description" fieldKey="description" problems={at("description")}>
        {(p) => <TextInput {...p} multiline value={head.description ?? ""} onCommit={(v) => onSetWorkflow("description", v || null)} />}
      </Field>
      <div className="grid grid-cols-2">
        <Field label="Category" fieldKey="category" problems={at("category")}>
          {(p) => (
            <select
              id={p.id}
              value={head.category ?? ""}
              aria-invalid={p.invalid}
              onChange={(e) => onSetWorkflow("category", e.target.value || null)}
              className={inputClass(p.invalid)}
            >
              <option value="">Project</option>
              {Object.entries(categoryLabel).map(([k, label]) => (
                <option key={k} value={k}>
                  {label}
                </option>
              ))}
              {head.category && !(head.category in categoryLabel) && <option value={head.category}>{head.category}</option>}
            </select>
          )}
        </Field>
        <div className="pt-5.5">
          <Check
            fieldKey="internal"
            checked={head.internal ?? false}
            label="Internal"
            help="Only for other blocks"
            problems={at("internal")}
            onChange={(on) => onSetWorkflow("internal", on)}
          />
        </div>
      </div>
      <EntryList spec={fieldsSpec(head)} problems={problems} focus={props.focus} onEntry={props.onEntry} />
      <EntryList spec={outputsSpec(head, props.ctx)} problems={problems} focus={props.focus} onEntry={props.onEntry} defaultOpen={false} />
      <Section title="Errors" summary={lines(head.errors)} defaultOpen={false}>
        <Field label="When it fails" fieldKey="errors" keyLabel="errors" help="Shown in the help of the block" problems={at("errors")}>
          {(p) => <TextInput {...p} multiline value={head.errors ?? ""} placeholder="e.g. Fails when no file matches source." onCommit={(v) => onSetWorkflow("errors", v || null)} />}
        </Field>
      </Section>
      <Section title="Example" summary={lines(head.example)} defaultOpen={false}>
        <Field label="Step in a workflow" fieldKey="example" keyLabel="example" help="YAML shown in the help of the block" problems={at("example")}>
          {(p) => <TextInput {...p} multiline mono value={head.example ?? ""} placeholder={`type: project.${head.name}`} onCommit={(v) => onSetWorkflow("example", v || null)} />}
        </Field>
      </Section>
      {props.plugin ? <PluginUsedBy uses={props.plugin.uses} /> : props.path && <UsedBy path={props.path} />}
    </div>
  );
}

/** The number of lines of a text for the summary of its section. */
const lines = (text?: string) => {
  const n = text ? text.replace(/\n$/, "").split("\n").length : 0;
  return n === 0 ? "" : `${n} ${n === 1 ? "line" : "lines"}`;
};

/** The YAML path of a key under with: or outputs: as in the problems (model.KeyPath), e.g. $.with.'source'. */
const keyPath = (base: string, name: string) => (/['\\]/.test(name) ? base : `${base}.'${name}'`);

function fieldsSpec(head: CompositeAction): EntryListSpec<NamedField> {
  return {
    list: "with",
    title: "Fields under with:",
    noun: "field",
    items: (head.fieldNames ?? []).map((name) => ({ ...head.with?.[name], name })),
    nameOf: (f) => f.name,
    valueOf: (f) => shown(f.default ?? f.example),
    subOf: (f) => [f.type ?? "string", f.format, f.required ? "required" : f.default !== undefined ? "default" : "optional"].filter(Boolean).join(" · "),
    pathOf: (f) => keyPath("$.with", f.name),
    newName: (taken) => nextName("field", taken),
    form: (f, _, row) => <FieldForm field={f} row={row} />,
  };
}

/** The fields of an entry under with: (ADR 0034). */
function FieldForm(props: { field: NamedField; row: EntryRowContext }) {
  const { field: f, row } = props;
  const { key, at, set } = row;
  // The chosen type counts at once: until the server has changed the file, f.type is still the old
  // one, and a default typed right after choosing the type would be written as text.
  const [chosen, setChosen] = useState<{ from?: string; to?: string } | null>(null);
  const type = chosen && chosen.from === f.type ? chosen.to : f.type;
  const typed = (v: string) => (v === "" ? null : typedValue(v, type));
  const string = (type ?? "string") === "string";
  return (
    <>
      {row.name("References to it ({{ with.… }}) are not renamed")}
      <div className="grid grid-cols-2">
        <TypeField fieldKey={key("type")} types={compositeFieldTypes} value={type} problems={at("type")} onSet={(t) => {
            setChosen({ from: f.type, to: t ?? undefined });
            set("type", t);
          }} />
        <div className="pt-5.5">
          <Check fieldKey={key("required")} checked={f.required ?? false} label="Required" help="required" problems={at("required")} onChange={(on) => set("required", on || null)} />
        </div>
      </div>
      <Field label="Default" fieldKey={key("default")} keyLabel="default" help={f.required ? "Not used while the field is required" : "Used when the step gives no value"} problems={at("default")}>
        {(p) => <TextInput {...p} mono value={shown(f.default)} placeholder="Empty: none" onCommit={(v) => set("default", typed(v))} />}
      </Field>
      <ChipsField
        label="Allowed values"
        fieldKey={key("enum")}
        keyLabel="enum"
        help="Empty: any value. With values, the step offers a selection"
        values={(f.enum ?? []).map(shown)}
        problems={at("enum")}
        onChange={(values) => set("enum", values.length > 0 ? values.map((v) => typedValue(v, type)) : null)}
      />
      {(string || f.format) && (
        <Field label="Format" fieldKey={key("format")} keyLabel="format" help="connection: a connection of the project; secret: masked; text: several lines" problems={at("format")}>
          {(p) => (
            <select id={p.id} value={f.format ?? ""} aria-invalid={p.invalid} onChange={(e) => set("format", e.target.value || null)} className={inputClass(p.invalid)}>
              <option value="">none</option>
              {compositeFormats.map((x) => (
                <option key={x} value={x}>
                  {x}
                </option>
              ))}
            </select>
          )}
        </Field>
      )}
      {(f.format === "connection" || (f.connectionTypes?.length ?? 0) > 0) && (
        <ChipsField
          label="Connection types"
          fieldKey={key("connectionTypes")}
          keyLabel="connectionTypes"
          help="Empty: any connection, e.g. sqlserver, m365"
          values={f.connectionTypes ?? []}
          problems={at("connectionTypes")}
          onChange={(values) => set("connectionTypes", values.length > 0 ? values : null)}
        />
      )}
      <Field label="Example" fieldKey={key("example")} keyLabel="example" help="Shows in the help" problems={at("example")}>
        {(p) => <TextInput {...p} mono value={shown(f.example)} onCommit={(v) => set("example", typed(v))} />}
      </Field>
      <DescriptionField fieldKey={key("description")} value={f.description} problems={at("description")} placeholder="Shown with the field in the step" onSet={(v) => set("description", v)} />
    </>
  );
}

function outputsSpec(head: CompositeAction, ctx: ExprContext): EntryListSpec<NamedOutput> {
  return {
    list: "outputs",
    title: "Outputs",
    noun: "output",
    items: (head.outputNames ?? []).map((name) => ({ value: "", ...head.outputs?.[name], name })),
    nameOf: (o) => o.name,
    valueOf: (o) => o.value,
    subOf: (o) => o.type ?? "string",
    pathOf: (o) => keyPath("$.outputs", o.name),
    newName: (taken) => nextName("output", taken),
    form: (o, _, row) => (
      <>
        {row.name("References to it (results.<step>.output.…) are not renamed")}
        <TypeField fieldKey={row.key("type")} types={compositeOutputTypes} value={o.type} problems={row.at("type")} onSet={(t) => row.set("type", t)} />
        <ExpressionField
          label="Value"
          fieldKey={row.key("value")}
          keyLabel="value"
          required
          help="Evaluated when the inner steps have succeeded; results.<id> are their results"
          problems={row.at("value")}
          value={o.value}
          placeholder="e.g. {{ results.copy.output }}"
          ctx={ctx}
          owner={o.name}
          onCommit={(v) => row.set("value", v)}
        />
        <DescriptionField fieldKey={row.key("description")} value={o.description} problems={row.at("description")} placeholder="Shown in the help" onSet={(v) => row.set("description", v)} />
      </>
    ),
  };
}

/**
 * The saved workflows and building blocks whose steps call this composite action
 * (GET /references, mockup E44 "Used by"), by file with the ids of the steps; a click
 * opens the file. Read again when the window gets the focus back.
 */
function UsedBy(props: { path: string }) {
  const [refs, setRefs] = useState<Reference[] | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let live = true;
    const load = () =>
      fetchReferences(props.path).then(
        (r) => live && (setRefs(r.filter((x) => x.field === "type")), setFailed(false)),
        () => live && setFailed(true),
      );
    void load();
    window.addEventListener("focus", load);
    return () => {
      live = false;
      window.removeEventListener("focus", load);
    };
  }, [props.path]);
  const byFile = new Map<string, string[]>();
  for (const r of refs ?? []) byFile.set(r.file, [...(byFile.get(r.file) ?? []), r.what.replace(/^action /, "")]);
  return <UsedByList byFile={refs ? byFile : null} failed={failed} />;
}

/**
 * The steps of the project with the type of a composite action of a plugin (S129c), from
 * GET /plugins (uses), by file; null while not known.
 */
function PluginUsedBy(props: { uses: { file: string; id: string }[] | null }) {
  const byFile = new Map<string, string[]>();
  for (const u of props.uses ?? []) byFile.set(u.file, [...(byFile.get(u.file) ?? []), u.id]);
  return <UsedByList byFile={props.uses ? byFile : null} failed={false} />;
}

/** The section "Used by": files with the ids of their steps; null while they are looked for. */
function UsedByList(props: { byFile: Map<string, string[]> | null; failed: boolean }) {
  const { byFile, failed } = props;
  const n = byFile?.size ?? 0;
  return (
    <Section title="Used by" summary={byFile ? `${n} ${n === 1 ? "file" : "files"}` : ""}>
      <div data-testid="used-by" className="mx-4 mb-3 text-xs">
        {failed ? (
          <p className="m-0 text-muted-foreground">The files that use it could not be read.</p>
        ) : byFile === null ? (
          <p className="m-0 text-muted-foreground">Looking for steps that use it…</p>
        ) : n === 0 ? (
          <p className="m-0 text-muted-foreground">No saved workflow or building block uses it yet.</p>
        ) : (
          <ul className="m-0 list-none p-0">
            {[...byFile].map(([file, steps]) => (
              <li key={file} className="flex items-baseline gap-2 py-0.5">
                <button
                  type="button"
                  onClick={() => openFile(file)}
                  className="min-w-0 cursor-pointer truncate border-0 bg-transparent p-0 text-left font-mono text-xs text-primary hover:underline"
                >
                  {file}
                </button>
                <span className="ml-auto shrink-0 font-mono text-2xs text-muted-foreground">{steps.join(", ")}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </Section>
  );
}
