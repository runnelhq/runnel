import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { tileColor, useCatalog, type Schema } from "../catalog";
import {
  entryNamePattern,
  idPattern,
  stepsKey,
  usedFields,
  valueTypes,
  type Action,
  type EntryEdit,
  type Output,
  type Parameter,
  type Problem,
  type TransformSchemas,
  type Workflow,
} from "../workflow";
import { ActionIcon, ArrowDownIcon, ArrowUpIcon, BookIcon, ChevronIcon, CloseIcon, DetectIcon, EyeIcon, PipelineIcon, PlugIcon, TrashIcon, WorkflowIcon } from "./Icons";
import { pluginInMessage } from "../plugins";
import { exprContext, useReference, type ExprContext } from "../expressions";
import type { ScriptContext } from "./ScriptInput";
import type { FieldValue, OnErrorChoices, PropertiesProps } from "./properties/types";
import { Check, Field, inputClass, ProblemList, problemsAt, Section, Segmented, TextInput } from "./properties/controls";
import { ExpressionField } from "./properties/ExpressionField";
import { FieldList, NoFields } from "./properties/FieldList";
import { LinkProperties, PipelineLinkProperties } from "./properties/LinkProperties";
import { SchemaField, useDeclaredParameters } from "./properties/SchemaField";
import { ForEachSection, MaxErrorsField, RetryFields, TransformExecution } from "./properties/Execution";
import { LastRun, WorkflowRun } from "./properties/RunResults";

export type { FieldValue, LinkChange, OnErrorChoices, PropertiesProps } from "./properties/types";
export { applyDelay } from "./properties/types";
export { Field, TextInput, inputClass } from "./properties/controls";
export { asExpression } from "./properties/ExpressionField";
export { SchemaField } from "./properties/SchemaField";

/**
 * Properties (mockup design/mockups/e7-properties.html) of the selected action – ID,
 * description, the configuration as a form generated from the JSON Schema of the
 * descriptor (ADR 0014) and the execution settings –, of the selected link, or of the
 * workflow when nothing is selected. Changes apply after a short pause or when leaving
 * the field; problems reported by the server appear at their field.
 */
export function PropertiesPanel(props: PropertiesProps) {
  const { workflow, selected, focus } = props;
  const actions = selected.actions;
  const index = actions.length === 1 ? (workflow.actions ?? []).findIndex((a) => a.id === actions[0]) : -1;
  const action = index >= 0 ? workflow.actions![index] : undefined;
  const link = actions.length === 0 && selected.links.length === 1 ? selected.links[0] : undefined;
  const count = actions.length + selected.links.length;
  const scroller = useRef<HTMLDivElement>(null);
  const ref = useReference();
  const ctx = useMemo(() => exprContext(ref, workflow), [ref, workflow]);

  // Shows and focuses a field, e.g. after a click on a problem; it lights up briefly.
  useEffect(() => {
    if (!focus) return;
    let frame = requestAnimationFrame(function find(tries = 0) {
      const el = scroller.current?.querySelector<HTMLElement>(`[data-field="${CSS.escape(focus.key)}"]`);
      if (!el) {
        if (tries < 20) frame = requestAnimationFrame(() => find(tries + 1));
        return;
      }
      el.scrollIntoView({ block: "nearest" });
      el.querySelector<HTMLElement>("input, textarea, select, button, .cm-content")?.focus({ preventScroll: true });
      el.classList.add("runnel-flash");
      setTimeout(() => el.classList.remove("runnel-flash"), 1200);
    });
    return () => cancelAnimationFrame(frame);
  }, [focus]);

  return (
    <section aria-label="Properties" className="flex min-h-0 w-[320px] shrink-0 flex-col border-l border-border bg-background">
      <div className="flex h-9 shrink-0 items-center justify-between border-b border-border pr-2 pl-4">
        <span className="label-caps">Properties</span>
        <button
          type="button"
          title="Hide properties"
          aria-label="Hide properties"
          onClick={props.onHide}
          className="grid size-6 cursor-pointer place-items-center rounded-sm border-0 bg-transparent text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <CloseIcon width={14} height={14} />
        </button>
      </div>
      <div ref={scroller} className="min-h-0 flex-1 overflow-auto pb-4">
        {action ? (
          // The key resets all fields when another action is selected.
          <ActionProperties key={action.id} {...props} ctx={ctx} action={action} index={index} />
        ) : link !== undefined && workflow.links?.[link] ? (
          workflow.kind === "pipeline" ? (
            <PipelineLinkProperties key={link} {...props} index={link} />
          ) : (
            <LinkProperties key={link} {...props} ctx={ctx} index={link} />
          )
        ) : count > 1 ? (
          <p className="mx-4 my-4 text-xs text-muted-foreground">
            {count} elements selected. Select one {workflow.kind === "pipeline" ? "transform" : "action"} or link to see its properties.
          </p>
        ) : workflow.kind === "pipeline" ? (
          <PipelineProperties {...props} ctx={ctx} />
        ) : (
          <WorkflowProperties {...props} ctx={ctx} />
        )}
      </div>
    </section>
  );
}

function ActionProperties(props: PropertiesProps & { action: Action; index: number; ctx: ExprContext }) {
  const { action, index, workflow, problems, onSet } = props;
  const pipeline = workflow.kind === "pipeline";
  const catalog = useCatalog(workflow.kind);
  const d = catalog.get(action.type);
  const base = `$.${stepsKey(workflow)}[${index}]`;
  const set = (field: string) => (value: FieldValue) => onSet(action.id, field, value);

  // Problems of this action, by field; the rest is listed at the top.
  const own = problems.filter((p) => p.path === base || p.path?.startsWith(base + "."));
  const used = new Set<Problem>();
  const at = (field: string, name?: string) => {
    const found = own.filter(
      (p) =>
        p.path === `${base}.${field}` ||
        p.path?.startsWith(`${base}.${field}.`) ||
        p.path?.startsWith(`${base}.${field}[`) ||
        (name !== undefined &&
          p.path === `${base}.with` &&
          // e.g. 'field "x" …' or, for code (core.script), 'script, line 2: syntax error: …'
          (p.message.includes(`field "${name}"`) || p.message.includes(`): ${name}, line `))),
    );
    found.forEach((p) => used.add(p));
    return found;
  };

  const ids = new Set((workflow.actions ?? []).map((a) => a.id));
  const incoming = (workflow.links ?? []).filter((l) => l.to === action.id && !l.disabled).length;
  const schema = d?.schema;
  // The fields of an input transform that can detect them have their own section (S46).
  const detect = pipeline && !!d?.detectFields;
  // Transforms with lookup data show its source and limit in a section of their own (mockup S23b).
  const lookup = pipeline && !!d?.infoInput;
  const all = Object.entries(schema?.properties ?? {}).filter(([name]) => !(detect && name === "fields"));
  const config = all.filter(([name]) => !(lookup && name === "maxRecords"));

  const declared = useDeclaredParameters(action);
  const listEnv = {
    fields: props.schemas?.[action.id]?.input?.fields ?? null,
    infoFields: props.schemas?.[action.id]?.info?.fields ?? null,
    sources: [...new Set((workflow.links ?? []).filter((l) => l.to === action.id && l.type !== "info" && !l.disabled).map((l) => l.from))],
    targets: (workflow.links ?? []).filter((l) => l.from === action.id && (l.type ?? "data") === "data" && !l.disabled).map((l) => l.to),
  };
  // The code of core.script is JavaScript (S73c): script, and in pipelines also init and end.
  const params = action.with?.params;
  const scriptCtx = (name: string): ScriptContext | undefined =>
    action.type === "core.script" && name !== "file"
      ? {
          record: pipeline && name === "script",
          fields: listEnv.fields,
          params: params && typeof params === "object" && !Array.isArray(params) ? Object.keys(params) : [],
        }
      : undefined;
  const field = ([name, s]: [string, Schema]) => (
    <SchemaField
      script={scriptCtx(name)}
      key={name}
      name={name}
      schema={s}
      required={schema?.required?.includes(name) ?? false}
      value={action.with?.[name]}
      problems={at(`with.${name}`, name)}
      ctx={props.ctx}
      owner={action.id}
      onChange={set(`with.${name}`)}
      onChangeMap={props.onSetMap ? (m) => props.onSetMap!(action.id, `with.${name}`, m) : undefined}
      onChangeList={props.onSetList ? (l) => props.onSetList!(action.id, `with.${name}`, l) : undefined}
      onChangeTexts={props.onSetTexts ? (t) => props.onSetTexts!(action.id, `with.${name}`, t) : undefined}
      listEnv={listEnv}
      mapHelp={name === "params" ? declared : undefined}
    />
  );
  const configFields = config.map(field);
  const lookupFields = all.filter(([name]) => lookup && name === "maxRecords").map(field);
  const execution = (
    <>
      <Field label="Timeout" fieldKey="timeout" help="Per attempt, e.g. 30s or 5m. Empty: no limit" problems={at("timeout")}>
        {(p) => <TextInput {...p} mono value={action.timeout ?? ""} onCommit={(v) => set("timeout")(v || null)} />}
      </Field>
      <RetryFields action={action} problems={[...at("retry")]} onSet={(f, v) => set(`retry.${f}`)(v)} />
      <Check
        fieldKey="continueOnError"
        checked={action.continueOnError ?? false}
        label="Continue on error"
        help="Failure links are not followed; the workflow continues as if it succeeded"
        onChange={(on) => set("continueOnError")(on ? true : null)}
      />
      <Field
        label="Join"
        fieldKey="join"
        problems={at("join")}
        help={
          incoming > 1
            ? action.join
              ? "When several incoming links apply: wait for all, start on the first, or run once per link"
              : "Not set: the project default applies (usually all)"
            : "Only for actions with several incoming links"
        }
      >
        {() => (
          <Segmented
            label="Join"
            value={action.join}
            disabled={incoming <= 1 && !action.join}
            options={[
              ["all", "All"],
              ["first", "First"],
              ["each", "Each"],
            ]}
            onChange={(v) => set("join")(v)}
          />
        )}
      </Field>
    </>
  );
  const summary = pipeline
    ? `copies ${action.copies || 1} · ${action.distribution || "copy"}` + (action.maxErrors ? ` · max errors ${action.maxErrors}` : "")
    : [action.timeout && "timeout", action.retry?.attempts && action.retry.attempts > 1 && `retry ${action.retry.attempts}×`, action.continueOnError && "continue on error"]
        .filter(Boolean)
        .join(" · ");
  const outgoing = (workflow.links ?? []).filter((l) => l.from === action.id && l.type === "data").length;
  // The fields of TransformExecution show their problems themselves, not in the list at the top.
  if (pipeline) ["copies", "distribution", "maxErrors"].forEach((f) => at(f));
  // A step of a plugin that cannot be used (not trusted, changed, cannot start; S52b2):
  // its message shows as the hint with "Open plugin" instead of in the list.
  const blockedBy = d ? undefined : own.find((p) => !used.has(p) && pluginInMessage(p.message));
  const blocked = blockedBy ? pluginInMessage(blockedBy.message) : null;
  const rest = own.filter((p) => !used.has(p) && p !== blockedBy);

  return (
    <div data-testid="properties">
      <div className="flex items-center gap-2.5 px-4 pt-3.5 pb-1.5">
        <span
          className="grid size-8 shrink-0 place-items-center rounded-md"
          style={d ? { background: tileColor(d), color: "var(--rn-tiefe-0)" } : { background: "var(--rn-tiefe-300)", color: "var(--rn-tiefe-800)" }}
        >
          <ActionIcon type={action.type} known={!!d} />
        </span>
        <div className="min-w-0">
          <h3 className="m-0 text-base leading-tight font-semibold">
            {d?.label ?? (blocked ? `${pipeline ? "Transform" : "Action"} of plugin ${blocked.name}` : `Unknown ${pipeline ? "transform" : "action"} type`)}
          </h3>
          <div className="flex items-center gap-1 font-mono text-2xs text-muted-foreground">
            {action.type}
            {d && props.onHelp && (
              <button
                type="button"
                aria-label={`Help for ${action.type}`}
                title="Open help (F1)"
                onClick={() => props.onHelp!(action.id)}
                className="grid size-5 cursor-pointer place-items-center rounded-full border border-border bg-transparent font-sans text-xs leading-none font-semibold text-muted-foreground hover:bg-accent hover:text-accent-foreground"
              >
                ?
              </button>
            )}
          </div>
        </div>
      </div>
      {!d && blocked ? (
        <div role="alert" className="mx-4 mt-1 mb-3 flex gap-2 rounded-md bg-danger-soft px-3 py-2.5 text-xs">
          <span className="font-bold text-destructive">✕</span>
          <div className="min-w-0">
            <b className="block">{blocked.title}</b>
            <span className="text-2xs text-muted-foreground">The step cannot run, and its fields are shown once the plugin can be used. Until then, edit them in YAML.</span>
            {props.onOpenPlugin && (
              <button
                type="button"
                onClick={() => props.onOpenPlugin!(blocked.name)}
                className="mt-2 flex h-6 cursor-pointer items-center gap-1.5 rounded-md border border-primary bg-primary px-2 text-2xs font-medium text-primary-foreground"
              >
                <PlugIcon width={12} height={12} />
                Open plugin {blocked.name}
              </button>
            )}
          </div>
        </div>
      ) : (
        <p className="mx-4 mt-0 mb-2 text-xs text-muted-foreground">
          {d ? d.description : "This type is not known to this version of Runnel. Change its configuration in the YAML view."}
        </p>
      )}
      {pipeline && d && props.onPreview && (
        <div className="mx-4 mb-3">
          <button
            type="button"
            onClick={() => props.onPreview!(action.id)}
            className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2.5 text-xs font-medium hover:bg-muted"
          >
            <EyeIcon width={14} height={14} />
            Preview data
          </button>
          <p className="mt-1 mb-0 text-2xs text-muted-foreground">
            Runs the pipeline up to <b>{action.id}</b> with the first records of its inputs; nothing is written
          </p>
        </div>
      )}
      <LastRun {...props} id={action.id} />
      {rest.length > 0 && (
        <ul className="mx-4 mt-0 mb-3 list-none rounded-md bg-danger-soft px-2.5 py-1.5 text-2xs text-destructive">
          {rest.map((p, i) => (
            <li key={i}>
              {p.severity === "error" ? "✖" : "⚠"} {p.message}
            </li>
          ))}
        </ul>
      )}
      <IdField id={action.id} taken={ids} onRename={(to) => props.onRename(action.id, to)} problems={at("id")} />
      {!pipeline && (
        <Field label="Description" fieldKey="description" problems={at("description")}>
          {(p) => (
            <TextInput {...p} value={action.description ?? ""} placeholder="Optional note shown in the run log" onCommit={(v) => set("description")(v || null)} />
          )}
        </Field>
      )}
      {lookup && <LookupData workflow={workflow} action={action}>{lookupFields}</LookupData>}
      {d && (
        <Section title="Configuration">
          {configFields.length > 0 ? (
            configFields
          ) : (
            <p className="mx-4 mt-0 mb-3 text-xs text-muted-foreground">This {pipeline ? "transform" : "action"} has no configuration.</p>
          )}
        </Section>
      )}
      {detect && (
        <FieldsSection value={action.with?.fields} problems={at("with.fields", "fields")} onDetect={props.onDetectFields && (() => props.onDetectFields!(action.id))} />
      )}
      {!pipeline && <ForEachSection action={action} at={at} set={set} ctx={props.ctx} />}
      <Section title="Execution" summary={summary || "defaults"}>
        {pipeline ? (
          <TransformExecution action={action} parallel={d ? !!d.parallel : true} outgoing={outgoing} at={at} set={set} />
        ) : (
          execution
        )}
      </Section>
      {d && props.onHelp && <OpenHelp onOpen={() => props.onHelp!(action.id)} />}
      {pipeline && <IncomingFields workflow={workflow} action={action} schemas={props.schemas} />}
    </div>
  );
}

/** The help of the step is in its own panel (mockup E15c): one line to open it. */
function OpenHelp(props: { onOpen: () => void }) {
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
function IdField(props: { id: string; taken: Set<string>; problems: Problem[]; onRename: (to: string) => void }) {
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

/** Properties of the workflow when nothing is selected (mockup E7, state "workflow"). */
function WorkflowProperties(props: PropertiesProps & { ctx: ExprContext }) {
  const { workflow, problems, onSetWorkflow } = props;
  const [localError, setLocalError] = useState<string | null>(null);
  return (
    <div data-testid="workflow-properties">
      <div className="flex items-center gap-2.5 px-4 pt-3.5 pb-1.5">
        <span className="grid size-8 shrink-0 place-items-center rounded-md bg-primary text-primary-foreground">
          <WorkflowIcon />
        </span>
        <div className="min-w-0">
          <h3 className="m-0 text-base leading-tight font-semibold">Workflow</h3>
        </div>
      </div>
      <p className="mx-4 mt-0 mb-2 text-xs text-muted-foreground">Nothing selected – properties of the workflow.</p>
      <WorkflowRun {...props} />
      <Field label="Name" fieldKey="name" required problems={problemsAt(problems, "$", "name")}>
        {(p) => <TextInput {...p} value={workflow.name ?? ""} onCommit={(v) => onSetWorkflow("name", v || null)} />}
      </Field>
      <Field label="Description" fieldKey="description" problems={problemsAt(problems, "$", "description")}>
        {(p) => (
          <TextInput {...p} multiline value={workflow.description ?? ""} onCommit={(v) => onSetWorkflow("description", v || null)} />
        )}
      </Field>
      <Section title="Settings">
        <Field
          label="Timeout"
          fieldKey="settings.timeout"
          help="Limits the whole run, e.g. 2h. Empty: no limit"
          problems={problemsAt(problems, "$", "settings.timeout")}
        >
          {(p) => (
            <TextInput
              {...p}
              mono
              value={workflow.settings?.timeout ?? ""}
              placeholder="Empty: no limit"
              onCommit={(v) => onSetWorkflow("settings.timeout", v || null)}
            />
          )}
        </Field>
        <Field
          label="Max. concurrent runs"
          fieldKey="settings.maxConcurrentRuns"
          help="How many runs of this workflow may run at the same time"
          problems={problemsAt(problems, "$", "settings.maxConcurrentRuns")}
          localError={localError}
        >
          {(p) => (
            <TextInput
              {...p}
              mono
              value={workflow.settings?.maxConcurrentRuns ? String(workflow.settings.maxConcurrentRuns) : ""}
              placeholder="Empty: no limit"
              onCommit={(v) => {
                const n = Number(v);
                if (v !== "" && (!Number.isInteger(n) || n < 1)) {
                  setLocalError("Enter a whole number of 1 or more");
                  return;
                }
                setLocalError(null);
                onSetWorkflow("settings.maxConcurrentRuns", v === "" ? null : n);
              }}
            />
          )}
        </Field>
        <OnErrorField kind="workflow" value={workflow.settings?.onError} choices={props.onErrorChoices} problems={problemsAt(problems, "$", "settings.onError")} onSet={(v) => onSetWorkflow("settings.onError", v)} />
      </Section>
      <EntrySection {...props} list="parameters" />
      <EntrySection {...props} list="outputs" defaultOpen={false} />
    </div>
  );
}

/**
 * Where the lookup data of a transform comes from (mockup S23b): the transform at the other
 * end of its info link, or a red note that it has none; children are its fields, e.g. maxRecords.
 */
function LookupData(props: { workflow: Workflow; action: Action; children: ReactNode }) {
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
function IncomingFields(props: { workflow: Workflow; action: Action; schemas?: Record<string, TransformSchemas> }) {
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
function FieldsSection(props: { value: unknown; problems: Problem[]; onDetect?: () => void }) {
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

/** Properties of the pipeline when nothing is selected: name, description, settings, parameters. */
function PipelineProperties(props: PropertiesProps & { ctx: ExprContext }) {
  const { workflow, problems, onSetWorkflow } = props;
  const settings = workflow.settings ?? {};
  return (
    <div data-testid="pipeline-properties">
      <div className="flex items-center gap-2.5 px-4 pt-3.5 pb-1.5">
        <span className="grid size-8 shrink-0 place-items-center rounded-md bg-primary text-primary-foreground">
          <PipelineIcon />
        </span>
        <div className="min-w-0">
          <h3 className="m-0 text-base leading-tight font-semibold">Pipeline</h3>
        </div>
      </div>
      <p className="mx-4 mt-0 mb-2 text-xs text-muted-foreground">Nothing selected – properties of the pipeline.</p>
      <Field label="Name" fieldKey="name" required problems={problemsAt(problems, "$", "name")}>
        {(p) => <TextInput {...p} value={workflow.name ?? ""} onCommit={(v) => onSetWorkflow("name", v || null)} />}
      </Field>
      <Field label="Description" fieldKey="description" problems={problemsAt(problems, "$", "description")}>
        {(p) => (
          <TextInput {...p} multiline value={workflow.description ?? ""} onCommit={(v) => onSetWorkflow("description", v || null)} />
        )}
      </Field>
      <Section title="Settings">
        <NumberSetting
          label="Batch size"
          field="batchSize"
          value={settings.batchSize}
          help="Records passed over a link at once. Empty: 500"
          problems={problems}
          onSet={onSetWorkflow}
        />
        <NumberSetting
          label="Buffer size"
          field="bufferSize"
          value={settings.bufferSize}
          help="Records a link holds before the transform before it waits. Empty: 10000"
          problems={problems}
          onSet={onSetWorkflow}
        />
        <Check
          fieldKey="settings.strict"
          checked={settings.strict ?? false}
          label="Strict"
          help="Every link needs known fields; unknown fields are errors instead of warnings"
          problems={problemsAt(problems, "$", "settings.strict")}
          onChange={(on) => onSetWorkflow("settings.strict", on ? true : null)}
        />
        <MaxErrorsField
          fieldKey="settings.maxErrors"
          value={settings.maxErrors}
          help="More records on the error links of all transforms fail the pipeline. Empty: no limit"
          problems={problemsAt(problems, "$", "settings.maxErrors")}
          onSet={(v) => onSetWorkflow("settings.maxErrors", v)}
        />
        <OnErrorField kind="pipeline" value={settings.onError} choices={props.onErrorChoices} problems={problemsAt(problems, "$", "settings.onError")} onSet={(v) => onSetWorkflow("settings.onError", v)} />
      </Section>
      <EntrySection {...props} list="parameters" />
    </div>
  );
}

/**
 * settings.onError (ADR 0027, S72b): the workflow started when a run fails, as a choice of the
 * workflows of the project. In project.yaml empty means none; in a workflow or pipeline empty
 * means the project default and "none" turns it off. A value that is not a workflow of the
 * project stays selectable, so that its problem shows here.
 */
export function OnErrorField(props: {
  kind: "project" | "workflow" | "pipeline";
  value?: string;
  choices?: OnErrorChoices;
  problems: Problem[];
  onSet: (value: string | null) => void;
}) {
  const { kind, value = "", choices } = props;
  const own = kind !== "project";
  const workflows = (choices?.workflows ?? []).filter((w) => w !== choices?.self);
  const options = value && !(own && value === "none") && !workflows.includes(value) ? [value, ...workflows] : workflows;
  const help = own
    ? `Workflow started when a run of this ${kind} fails (not for runs in the editor). Project default: the one of project.yaml`
    : "Workflow started when a run fails (not for runs in the editor); it gets the FAILED_… parameters it declares";
  return (
    <Field label="On error" fieldKey="settings.onError" help={help} problems={props.problems}>
      {(p) => (
        <select
          id={p.id}
          value={value}
          onChange={(e) => props.onSet(e.target.value || null)}
          className={inputClass(p.invalid, true) + " cursor-pointer"}
        >
          {own ? (
            <>
              <option value="">{choices?.project ? `Project default (${choices.project})` : "Project default (none)"}</option>
              <option value="none">None</option>
            </>
          ) : (
            <option value="">None</option>
          )}
          {options.map((w) => (
            <option key={w} value={w}>
              {w}
            </option>
          ))}
        </select>
      )}
    </Field>
  );
}

/** A setting that is a whole number of 1 or more; empty removes it (the default applies). */
function NumberSetting(props: {
  label: string;
  field: string;
  value: number | undefined;
  help: string;
  problems: Problem[];
  onSet: (field: string, value: FieldValue) => void;
}) {
  const [localError, setLocalError] = useState<string | null>(null);
  const key = `settings.${props.field}`;
  return (
    <Field label={props.label} fieldKey={key} help={props.help} problems={problemsAt(props.problems, "$", key)} localError={localError}>
      {(p) => (
        <TextInput
          {...p}
          mono
          value={props.value ? String(props.value) : ""}
          placeholder="Empty: default"
          onCommit={(v) => {
            const n = Number(v);
            if (v !== "" && (!Number.isInteger(n) || n < 1)) {
              setLocalError("Enter a whole number of 1 or more");
              return;
            }
            setLocalError(null);
            props.onSet(key, v === "" ? null : n);
          }}
        />
      )}
    </Field>
  );
}

type Entry = Parameter | Output;

/**
 * The parameters (workflows and pipelines) or outputs (workflows) as rows; a click opens
 * a row as a form (mockup design/mockups/e7c-parameters.html). "+ Add" appends an entry
 * whose name is selected for typing, ↑/↓ change the order, Delete removes it (with Undo).
 */
function EntrySection(props: PropertiesProps & { list: "parameters" | "outputs"; ctx: ExprContext; defaultOpen?: boolean }) {
  const { list, workflow, problems, focus, onEntry } = props;
  const items: Entry[] = (list === "parameters" ? workflow.parameters : workflow.outputs) ?? [];
  const noun = list === "parameters" ? "parameter" : "output";
  const [open, setOpen] = useState<number | null>(null);
  const [added, setAdded] = useState<number | null>(null);
  // A problem or field to show opens its row (and the section).
  const target = focus?.key.match(new RegExp(`^${list}\\[(\\d+)\\]`));
  const reveal = target ? focus!.seq : 0;
  useEffect(() => {
    if (target) setOpen(Number(target[1]));
  }, [reveal]); // eslint-disable-line react-hooks/exhaustive-deps
  const add = () => {
    const names = new Set(items.map((e) => e.name));
    const base = list === "parameters" ? "PARAM" : "OUTPUT";
    let n = 1;
    while (names.has(`${base}_${n}`)) n++;
    onEntry?.({ list, op: "add", name: `${base}_${n}` });
    setOpen(items.length);
    setAdded(items.length);
  };
  const own = (p: Problem) => new RegExp(`^\\$\\.${list}\\[\\d+\\]`).test(p.path ?? "");
  return (
    <Section title={list === "parameters" ? "Parameters" : "Outputs"} summary={String(items.length)} defaultOpen={props.defaultOpen} reveal={reveal}>
      <div data-field={list}>
        {items.length > 0 && (
          <div role="list" aria-label={list === "parameters" ? "Parameters" : "Outputs"} className="mx-4 mb-2 rounded-md border border-border">
            {items.map((item, i) => (
              <EntryRow
                key={i}
                list={list}
                index={i}
                count={items.length}
                item={item}
                open={open === i}
                selectName={added === i}
                taken={new Set(items.filter((_, j) => j !== i).map((e) => e.name))}
                problems={problems.filter((p) => p.path === `$.${list}[${i}]` || p.path?.startsWith(`$.${list}[${i}].`))}
                ctx={props.ctx}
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
        {onEntry && (
          <button
            type="button"
            onClick={add}
            className="mx-4 mb-3 cursor-pointer border-0 bg-transparent p-0 text-xs font-medium text-primary"
          >
            + Add {noun}
          </button>
        )}
      </div>
    </Section>
  );
}

function EntryRow(props: {
  list: "parameters" | "outputs";
  index: number;
  count: number;
  item: Entry;
  open: boolean;
  /** The entry was just added: its name is selected for typing. */
  selectName: boolean;
  taken: Set<string>;
  problems: Problem[];
  ctx: ExprContext;
  onToggle: () => void;
  onEntry: (e: EntryEdit) => void;
}) {
  const { list, index, item, problems } = props;
  const param = list === "parameters" ? (item as Parameter) : null;
  const output = list === "outputs" ? (item as Output) : null;
  const noun = param ? "parameter" : "output";
  const base = `$.${list}[${index}]`;
  const key = (f: string) => `${list}[${index}].${f}`;
  // Problems of the entry itself name the missing field, e.g. 'missing required field "value"'.
  const missing = (p: Problem) => (p.path === base ? p.message.match(/missing required field "(\w+)"/)?.[1] : undefined);
  const at = (f: string) => [...problems.filter((p) => missing(p) === f && f !== "name"), ...problemsAt(problems, base, f)];
  const set = (field: string, value: EntryEdit["value"]) => props.onEntry({ list, op: "set", index, field, value });
  const value = param ? (param.default ?? "") : (output?.value ?? "");
  const hasError = problems.some((p) => p.severity === "error");
  // An opened row is scrolled into view (decision for mockup E7c).
  const row = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (props.open) row.current?.scrollIntoView?.({ block: "nearest" });
  }, [props.open]);
  return (
    <div ref={row} role="listitem" data-testid={`${list}-${index}`} className={"border-b border-border last:border-b-0" + (props.open ? " bg-accent/40" : "")}>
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
        <b className={"truncate font-mono" + (hasError ? " text-destructive" : "")}>{item.name || "(no name)"}</b>
        <span className="max-w-[120px] truncate font-mono">
          {hasError && <span className="font-bold text-destructive">✖ </span>}
          {value}
        </span>
        <small className="col-start-2 col-end-4 font-mono text-2xs text-muted-foreground">
          {item.type ?? "string"}
          {param ? ` · ${param.required ? "required" : "optional"}` : ""}
        </small>
      </button>
      {props.open && (
        <div className="bg-background pt-2.5">
          <EntryName
            fieldKey={key("name")}
            name={item.name}
            taken={props.taken}
            select={props.selectName}
            problems={[...problems.filter((p) => p.path === base && (missing(p) ?? "name") === "name"), ...problemsAt(problems, base, "name")]}
            onRename={(to) => set("name", to)}
          />
          <div className="grid grid-cols-2">
            <Field label="Type" fieldKey={key("type")} keyLabel="type" problems={at("type")}>
              {(p) => (
                <select
                  id={p.id}
                  value={item.type ?? "string"}
                  aria-invalid={p.invalid}
                  onChange={(e) => set("type", e.target.value === "string" ? null : e.target.value)}
                  className={inputClass(p.invalid)}
                >
                  {valueTypes.map((t) => (
                    <option key={t} value={t}>
                      {t}
                    </option>
                  ))}
                </select>
              )}
            </Field>
            {param && (
              <div className="pt-[22px]">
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
                help={
                  param.required
                    ? "Not used while the parameter is required"
                    : "Used when the run gives no value; may be an expression {{ … }}"
                }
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
          <Field label="Description" fieldKey={key("description")} keyLabel="description" problems={at("description")}>
            {(p) => (
              <TextInput
                {...p}
                value={item.description ?? ""}
                placeholder={param ? "Shown in the run dialog" : "Optional note"}
                onCommit={(v) => set("description", v || null)}
              />
            )}
          </Field>
          <div className="flex items-center gap-1 px-4 pb-2.5">
            <SmallIconButton title="Move up" disabled={index === 0} onClick={() => props.onEntry({ list, op: "move", index, by: -1 })}>
              <ArrowUpIcon width={14} height={14} />
            </SmallIconButton>
            <SmallIconButton
              title="Move down"
              disabled={index === props.count - 1}
              onClick={() => props.onEntry({ list, op: "move", index, by: 1 })}
            >
              <ArrowDownIcon width={14} height={14} />
            </SmallIconButton>
            <button
              type="button"
              title="Delete (Undo with Ctrl+Z)"
              onClick={() => props.onEntry({ list, op: "delete", index })}
              className="ml-auto inline-flex h-[26px] cursor-pointer items-center gap-1.5 rounded-md border border-destructive bg-background px-2.5 text-xs font-medium text-destructive hover:bg-danger-soft"
            >
              <TrashIcon width={14} height={14} />
              Delete {noun}
            </button>
          </div>
        </div>
      )}
    </div>
  );
}

function SmallIconButton(props: { title: string; disabled?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      title={props.title}
      aria-label={props.title}
      disabled={props.disabled}
      onClick={props.onClick}
      className="grid size-[26px] cursor-pointer place-items-center rounded-md border border-input bg-background text-foreground hover:bg-muted disabled:cursor-default disabled:opacity-50"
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
      help="References to it (${…}, params.…) are not renamed"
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
function ChipsField(props: {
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
            "flex min-h-[30px] flex-wrap items-center gap-1 rounded-md border bg-background px-1 py-[3px] " +
            (p.invalid ? "border-destructive" : "border-input")
          }
        >
          {values.map((v) => (
            <span key={v} className="inline-flex h-[22px] items-center gap-1 rounded-sm bg-secondary pr-0.5 pl-2 font-mono text-2xs text-secondary-foreground">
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
            className="min-w-[80px] flex-1 border-0 bg-transparent px-1 font-mono text-xs text-foreground outline-none placeholder:font-sans placeholder:text-muted-foreground"
          />
        </div>
      )}
    </Field>
  );
}
