import { useEffect, useMemo, useState } from "react";
import { useConnectionTypes, type Schema } from "../../catalog";
import { graphOf, validate, type Action, type KeyValue, type Problem } from "../../workflow";
import type { ExprContext } from "../../expressions";
import { useConnections } from "../../reference";
import { blockLabel, blocksOf, useProjectFiles } from "../../files";
import { requestHelp } from "../../help";
import { SecretInput } from "../SecretField";
import { ExpressionInput, ScriptInput } from "../lazy";
import type { ScriptContext } from "../ScriptInput";
import { ListField } from "../ListField";
import type { FieldValue } from "./types";
import { Check, Field, inputClass, TextInput } from "./controls";
import { ExpressionField } from "./ExpressionField";

/** A field of the configuration, rendered from its JSON Schema. */
export function SchemaField(props: {
  name: string;
  schema: Schema;
  required: boolean;
  value: unknown;
  problems: Problem[];
  ctx: ExprContext;
  /** Id of the action, shown in the larger editor. */
  owner: string;
  onChange: (value: FieldValue) => void;
  /** Sets a mapping (fields of type object without properties, e.g. params). */
  onChangeMap?: (map: { key: string; value: string }[]) => void;
  /** Help for a mapping, e.g. the parameters a called workflow declares. */
  mapHelp?: string;
  /** Sets a list (E14); without them, lists are changed in the YAML view. */
  onChangeList?: (list: KeyValue[][] | null) => void;
  onChangeTexts?: (texts: string[] | null) => void;
  /** The field holds JavaScript (core.script, S73c): a code field with its suggestions. */
  script?: ScriptContext;
  /** Fields of the incoming records and targets of the data links, offered in lists (E14b). */
  listEnv?: {
    fields: { name: string; type?: string }[] | null;
    targets: string[];
    infoFields?: { name: string; type?: string }[] | null;
    /** Each entry with a name is a field the later entries can use (core.calculate). */
    sequential?: boolean;
    /** Ids of the transforms the data links to this one come from (runnel-source, S23c). */
    sources?: string[];
  };
}) {
  const { name, schema: s, value } = props;
  const [localError, setLocalError] = useState<string | null>(null);
  const label = name.charAt(0).toUpperCase() + name.slice(1).replace(/([a-z])([A-Z])/g, "$1 $2").toLowerCase();
  const key = `with.${name}`;
  const scalar = value === undefined || value === null || ["string", "number", "boolean"].includes(typeof value);
  const plainObject = value !== null && typeof value === "object" && !Array.isArray(value);

  // A mapping of names to values (e.g. the parameters given to a sub-workflow, mockup S25a "foreach").
  if (s.type === "object" && !s.properties && props.onChangeMap && (value === undefined || value === null || plainObject)) {
    return (
      <KeyValueField
        label={label}
        fieldKey={key}
        required={props.required}
        help={props.mapHelp ?? s.description}
        problems={props.problems}
        value={(value ?? {}) as Record<string, unknown>}
        ctx={props.ctx}
        owner={props.owner}
        onChange={props.onChangeMap}
      />
    );
  }
  // A list, edited as table, cards or chips (mockup E14); problems of an entry are shown at it (E14b).
  const entryAt = (p: Problem) => p.path?.match(new RegExp(`\\.with\\.${name}\\[(\\d+)\\]`));
  const entryProblems = props.problems.flatMap((p) => {
    const m = entryAt(p);
    return m ? [{ index: Number(m[1]), message: p.message, warning: p.severity === "warning" }] : [];
  });
  const listProblems = props.problems.filter((p) => !entryAt(p));
  if (s.type === "array" && props.onChangeList && props.onChangeTexts && (value === undefined || value === null || Array.isArray(value))) {
    return (
      <Field label={label} fieldKey={key} required={props.required} help={s.description} problems={listProblems}>
        {(p) => (
          <ListField
            name={name}
            labelId={p.labelId}
            schema={s}
            value={value}
            env={{ ctx: props.ctx, fields: props.listEnv?.fields ?? null, targets: props.listEnv?.targets ?? [], infoFields: props.listEnv?.infoFields ?? null, sequential: props.listEnv?.sequential }}
            problems={entryProblems}
            onList={props.onChangeList!}
            onTexts={props.onChangeTexts!}
          />
        )}
      </Field>
    );
  }
  if (!scalar || s.type === "array" || s.type === "object") {
    return (
      <Field label={label} fieldKey={key} required={props.required} help={s.description} problems={props.problems}>
        {() => <p className="m-0 rounded-md bg-muted px-2 py-1.5 text-2xs text-muted-foreground">Lists and nested values are changed in the YAML view.</p>}
      </Field>
    );
  }
  if (s.type === "boolean") {
    return (
      <Check
        fieldKey={`with.${name}`}
        checked={value === true}
        label={label}
        help={s.description}
        problems={props.problems}
        onChange={(on) => props.onChange(on ? true : null)}
      />
    );
  }
  // The transform a data link to this one comes from, e.g. left and right of core.merge-join (S23c).
  if (s.format === "runnel-source" && props.listEnv?.sources) {
    const current = value === undefined || value === null ? "" : String(value);
    const sources = props.listEnv.sources;
    const options = current === "" || sources.includes(current) ? sources : [...sources, current];
    return (
      <Field label={label} fieldKey={key} required={props.required} help={s.description} problems={props.problems}>
        {(p) => (
          <select
            id={p.id}
            value={current}
            aria-invalid={p.invalid}
            onChange={(e) => props.onChange(e.target.value === "" ? null : e.target.value)}
            className={inputClass(p.invalid) + " font-mono" + (current === "" ? " text-muted-foreground" : "")}
          >
            <option value="">Not set</option>
            {options.map((id) => (
              <option key={id} value={id}>
                {sources.includes(id) ? id : `${id} (no data link)`}
              </option>
            ))}
          </select>
        )}
      </Field>
    );
  }
  // A secret: only the reference and its state per environment (mockup S39f, S39c2b).
  if (s.format === "runnel-secret" && s.type === "string" && (value === undefined || value === null || typeof value === "string")) {
    return (
      <Field label={label} fieldKey={key} required={props.required} help={s.description} problems={props.problems}>
        {(p) => <SecretInput id={p.id} invalid={p.invalid} value={(value as string | undefined) ?? ""} onChange={props.onChange} />}
      </Field>
    );
  }
  // The connection of a step: those of the project with a fitting type; a name with ${…}
  // or {{ … }} stays a text field.
  if (s.format === "runnel-connection" && !/\$\{|\{\{/.test(String(value ?? ""))) {
    return <ConnectionField label={label} fieldKey={key} required={props.required} schema={s} problems={props.problems} value={value} onChange={props.onChange} />;
  }
  if (s.enum && s.enum.length > 0) {
    const current = value === undefined ? "" : String(value);
    return (
      <Field label={label} fieldKey={key} required={props.required} help={s.description} problems={props.problems}>
        {(p) => (
          <select
            id={p.id}
            value={current}
            aria-invalid={p.invalid}
            onChange={(e) => props.onChange(e.target.value === "" ? null : e.target.value)}
            className={inputClass(p.invalid) + (current === "" ? " text-muted-foreground" : "")}
          >
            <option value="">{s.default !== undefined ? `${String(s.default)} (default)` : "Not set"}</option>
            {s.enum!.map((v) => (
              <option key={String(v)} value={String(v)}>
                {String(v)}
              </option>
            ))}
          </select>
        )}
      </Field>
    );
  }

  const numeric = s.type === "integer" || s.type === "number";
  const example = s.examples?.[0];
  const placeholder =
    s.default !== undefined ? `${String(s.default)} (default)` : example !== undefined ? `e.g. ${String(example)}` : undefined;
  let help = s.description;
  if (props.required && !help) help = "Required";
  if (s.format === "runnel-script" && props.script && (value === undefined || value === null || typeof value === "string")) {
    return (
      <ScriptField
        label={label}
        fieldKey={key}
        name={name}
        required={props.required}
        help={help}
        problems={props.problems}
        value={value ?? ""}
        ctx={props.script}
        onCommit={(v) => props.onChange(v === "" ? null : v)}
      />
    );
  }
  if (!numeric) {
    // Text fields take ${…} variables and {{ … }} expressions (roadmap S35a).
    const text = value === undefined || value === null ? "" : String(value);
    return (
      <ExpressionField
        label={label}
        fieldKey={key}
        required={props.required}
        help={help}
        problems={props.problems}
        value={text}
        placeholder={placeholder}
        multiline={s.format === "runnel-text" || s.format === "runnel-sql" || s.format === "runnel-script"}
        ctx={props.ctx}
        owner={props.owner}
        field={{ action: props.owner, key }}
        onCommit={(v) => props.onChange(v === "" ? null : v)}
      />
    );
  }
  return (
    <Field label={label} fieldKey={key} required={props.required} help={help} problems={props.problems} localError={localError}>
      {(p) => (
        <TextInput
          {...p}
          value={value === undefined || value === null ? "" : String(value)}
          placeholder={placeholder}
          mono={numeric || s.format === "runnel-duration"}
          multiline={s.format === "runnel-text"}
          onCommit={(v) => {
            if (v === "") {
              setLocalError(null);
              return props.onChange(null);
            }
            if (numeric && !v.includes("${") && !v.includes("{{")) {
              const n = Number(v);
              if (v.trim() === "" || Number.isNaN(n) || (s.type === "integer" && !Number.isInteger(n))) {
                setLocalError(s.type === "integer" ? "Enter a whole number" : "Enter a number");
                return;
              }
              setLocalError(null);
              return props.onChange(n);
            }
            setLocalError(null);
            props.onChange(v);
          }}
        />
      )}
    </Field>
  );
}

/**
 * The connection of a step (ADR 0022): a choice of the connections of the project whose
 * type the step accepts; a name that is not among them stays selectable and is marked.
 */
function ConnectionField(props: {
  label: string;
  fieldKey: string;
  required?: boolean;
  schema: Schema;
  problems: Problem[];
  value: unknown;
  onChange: (value: string | null) => void;
}) {
  const all = useConnections();
  const connectionTypes = useConnectionTypes();
  const types = props.schema["x-runnel-connection"] ?? [];
  const fitting = (all ?? []).filter((c) => types.length === 0 || types.includes(c.type));
  const current = props.value === undefined || props.value === null ? "" : String(props.value);
  const known = fitting.some((c) => c.name === current);
  const other = (all ?? []).find((c) => c.name === current);
  const help =
    all && fitting.length === 0
      ? `No connection of type ${types.join(" or ")} in the project yet`
      : props.schema.description;
  // The help of the type of the chosen connection, or of the first type the step accepts (mockup E15f).
  const helpType = other?.type ?? types[0];
  const label = (helpType && connectionTypes.get(helpType)?.label) || helpType;
  return (
    <Field
      label={props.label}
      fieldKey={props.fieldKey}
      required={props.required}
      help={help}
      problems={props.problems}
      labelEnd={
        helpType && (
          <button
            type="button"
            aria-label={`Help for ${label}`}
            title={`Help for the connection type ${label}`}
            onClick={() => requestHelp(helpType, "connection", true)}
            className="grid size-4 cursor-pointer place-items-center self-center rounded-full border border-border bg-transparent text-[10px] leading-none font-semibold text-muted-foreground hover:bg-accent hover:text-accent-foreground"
          >
            ?
          </button>
        )
      }
    >
      {(p) => (
        <select
          id={p.id}
          value={current}
          aria-invalid={p.invalid}
          onChange={(e) => props.onChange(e.target.value === "" ? null : e.target.value)}
          className={inputClass(p.invalid) + " font-mono" + (current === "" ? " text-muted-foreground" : "")}
        >
          <option value="">Not set</option>
          {fitting.map((c) => (
            <option key={c.name} value={c.name}>
              {types.length > 1 ? `${blockLabel(c.name, c.file)} (${c.type})` : blockLabel(c.name, c.file)}
            </option>
          ))}
          {current !== "" && !known && (
            <option value={current}>{other ? `${current} (type ${other.type} does not fit)` : `${current} (not found)`}</option>
          )}
        </select>
      )}
    </Field>
  );
}

/** JavaScript of core.script (S73c): problems of the code are marked at their line. */
function ScriptField(props: {
  label: string;
  fieldKey: string;
  name: string;
  required?: boolean;
  help?: string;
  problems: Problem[];
  value: string;
  ctx: ScriptContext;
  onCommit: (value: string) => void;
}) {
  const { problems, name } = props;
  const lines = useMemo(
    () =>
      problems.flatMap((p) => {
        const m = new RegExp(`\\b${name}, line (\\d+): `).exec(p.message);
        return m ? [{ line: Number(m[1]), message: p.message }] : [];
      }),
    [problems, name],
  );
  return (
    <Field label={props.label} fieldKey={props.fieldKey} required={props.required} help={props.help} problems={problems}>
      {(p) => <ScriptInput labelId={p.labelId} invalid={p.invalid} value={props.value} problems={lines} ctx={props.ctx} onCommit={props.onCommit} />}
    </Field>
  );
}

/**
 * The parameters a called workflow or pipeline declares, as help for with.params
 * (mockup S25a, state "foreach"), e.g. "Declared by total.pipeline.yaml: FILE (required)".
 * The call names it by name (ADR 0032); its file is found among the files of the project.
 * Names with ${…} or {{ … }} are known only when the action runs.
 */
export function useDeclaredParameters(action: Action): string | undefined {
  const kind = action.type === "core.run-workflow" ? "workflow" : action.type === "core.run-pipeline" ? "pipeline" : null;
  const target = kind ? action.with?.[kind] : undefined;
  const files = useProjectFiles();
  const name = typeof target === "string" && !target.includes("${") && !target.includes("{{") ? target : null;
  const path = kind && name ? (blocksOf(files, kind).find((b) => b.name === name)?.path ?? null) : null;
  const [declared, setDeclared] = useState<{ path: string; text: string } | null>(null);
  useEffect(() => {
    if (!path) return;
    let cancelled = false;
    validate(path).then(
      (v) => {
        const g = graphOf(v);
        if (cancelled || !g) return;
        const params = (g.parameters ?? []).map((p) => (p.required ? `${p.name} (required)` : p.name));
        const file = path.slice(path.lastIndexOf("/") + 1);
        setDeclared({ path, text: params.length > 0 ? `Declared by ${file}: ${params.join(", ")}` : `${file} declares no parameters` });
      },
      () => undefined,
    );
    return () => {
      cancelled = true;
    };
  }, [path]);
  return declared && declared.path === path ? declared.text : undefined;
}

/**
 * A mapping of names to values, e.g. the parameters given to a sub-workflow: one row per
 * entry with the name and the value (with expressions), × removes, "+ Add" adds a row.
 * The whole mapping is written when a row is changed.
 */
function KeyValueField(props: {
  label: string;
  fieldKey: string;
  required: boolean;
  help?: string;
  problems: Problem[];
  value: Record<string, unknown>;
  ctx: ExprContext;
  owner: string;
  onChange: (map: { key: string; value: string }[]) => void;
}) {
  const fromValue = () => Object.entries(props.value).map(([key, v]) => ({ key, value: v === null || v === undefined ? "" : typeof v === "string" ? v : JSON.stringify(v) }));
  const [rows, setRows] = useState(fromValue);
  const [error, setError] = useState<string | null>(null);
  const signature = JSON.stringify(props.value);
  useEffect(() => setRows(fromValue()), [signature]); // eslint-disable-line react-hooks/exhaustive-deps -- signature stands for props.value, a new object every render
  const commit = (next: { key: string; value: string }[]) => {
    setRows(next);
    const filled = next.filter((r) => r.key.trim() !== "");
    const keys = filled.map((r) => r.key.trim());
    const bad = keys.find((k) => !/^[A-Za-z_][A-Za-z0-9_-]*$/.test(k));
    const dup = keys.find((k, i) => keys.indexOf(k) !== i);
    if (bad || dup) {
      setError(bad ? `“${bad}”: use letters, digits, - and _, starting with a letter` : `“${dup}” is listed twice`);
      return;
    }
    setError(null);
    const map = filled.map((r) => ({ key: r.key.trim(), value: r.value }));
    if (JSON.stringify(map) !== JSON.stringify(fromValue())) props.onChange(map);
  };
  return (
    <Field
      label={props.label}
      fieldKey={props.fieldKey}
      required={props.required}
      help={props.help}
      problems={props.problems}
      localError={error}
    >
      {(p) => (
        <div data-testid={`map-${props.fieldKey}`}>
          {rows.map((row, i) => (
            <div key={i} className="mb-1.5 grid grid-cols-[96px_1fr_24px] items-start gap-1.5">
              <input
                aria-label={`Name ${i + 1}`}
                value={row.key}
                placeholder="NAME"
                onChange={(e) => setRows(rows.map((r, j) => (j === i ? { ...r, key: e.target.value } : r)))}
                onBlur={() => commit(rows)}
                onKeyDown={(e) => e.key === "Enter" && commit(rows)}
                className={inputClass(p.invalid, true)}
              />
              <ExpressionInput
                labelId={p.labelId}
                invalid={false}
                value={row.value}
                problems={[]}
                ctx={props.ctx}
                testId={`map-value-${i}`}
                onCommit={(v) => commit(rows.map((r, j) => (j === i ? { ...r, value: v } : r)))}
              />
              <button
                type="button"
                title="Remove"
                aria-label={`Remove ${row.key || `row ${i + 1}`}`}
                onClick={() => commit(rows.filter((_, j) => j !== i))}
                className="grid h-7.5 cursor-pointer place-items-center rounded-sm border-0 bg-transparent text-muted-foreground hover:bg-muted hover:text-foreground"
              >
                ×
              </button>
            </div>
          ))}
          <button
            type="button"
            onClick={() => setRows([...rows, { key: "", value: "" }])}
            className="cursor-pointer border-0 bg-transparent p-0 text-xs font-medium text-primary"
          >
            + Add {props.label === "Params" ? "parameter" : "entry"}
          </button>
        </div>
      )}
    </Field>
  );
}
