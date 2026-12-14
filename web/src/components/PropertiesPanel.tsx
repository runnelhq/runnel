import { useEffect, useMemo, useRef, type ReactNode } from "react";
import { compositeFile, compositeSource, isComposite, tileColor, useCatalog, type Schema } from "../catalog";
import { openFile } from "../reference";
import { keyHint } from "../shortcuts";
import { stepsKey, type Action, type Problem } from "../workflow";
import { ActionIcon, CloseIcon, EyeIcon, PlugIcon } from "./Icons";
import { pluginInMessage } from "../plugins";
import { exprContext, useReference, withRecord, type ExprContext } from "../expressions";
import type { ScriptContext } from "./ScriptInput";
import type { FieldValue, PropertiesProps } from "./properties/types";
import { Check, Field, ProblemList, ReadOnly, Section, Segmented, TextInput } from "./properties/controls";
import { LinkProperties, PipelineLinkProperties } from "./properties/LinkProperties";
import { SchemaField, useDeclaredParameters } from "./properties/SchemaField";
import { ForEachSection, RetryFields, TransformExecution } from "./properties/Execution";
import { LastRun } from "./properties/RunResults";
import { FieldsSection, IdField, IncomingFields, LookupData, OpenHelp } from "./properties/ActionSections";
import { PipelineProperties, WorkflowProperties } from "./properties/FileProperties";
import { CompositeHead } from "./properties/CompositeHead";
import { effectiveJoin, isJoinMode, JoinSymbol, joinModes, joinName, joinTitle } from "../join";
import { usePropertiesWidth } from "../panels";
import { ResizeHandle } from "./Splitter";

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
  const ctx = useMemo(() => exprContext(ref, workflow, props.head), [ref, workflow, props.head]);
  // The width is shared with the sidebar: while the panel is shown, the sidebar gives way after it (mockup E27).
  const { width, onOpen } = usePropertiesWidth();
  useEffect(() => {
    onOpen(true);
    return () => onOpen(false);
  }, [onOpen]);

  // Shows and focuses a field, e.g. after a click on a problem; it lights up briefly.
  useEffect(() => {
    if (!focus) return;
    let frame = requestAnimationFrame(function find(tries = 0) {
      const el = scroller.current?.querySelector<HTMLElement>(`[data-field="${CSS.escape(focus.key)}"]`);
      // A field that is still being loaded (aria-busy) cannot take the focus yet.
      if (!el || el.querySelector("[aria-busy]")) {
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
    <section aria-label="Properties" className="relative flex min-h-0 shrink-0 flex-col border-l border-border bg-background" style={{ width: width.value }}>
      <ResizeHandle
        label="Resize properties"
        orientation="vertical"
        value={width.value}
        min={width.min}
        max={width.max}
        sign={-1}
        onSize={width.set}
        className="inset-y-0 -left-0.75 w-1.5"
      />
      <div className="flex h-9 shrink-0 items-center justify-between border-b border-border pr-2 pl-4">
        <span className="label-caps">{props.plugin ? "Properties · read only" : "Properties"}</span>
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
        <ReadOnly.Provider value={!!props.plugin}>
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
        ) : props.head ? (
          <CompositeHead {...props} head={props.head} ctx={ctx} />
        ) : workflow.kind === "pipeline" ? (
          <PipelineProperties {...props} ctx={ctx} />
        ) : (
          <WorkflowProperties {...props} ctx={ctx} />
        )}
        </ReadOnly.Provider>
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
  // A transform with incoming data links gets record in its expressions, with the fields
  // of the incoming records where the check knows them (as for runnel-field).
  const inputFields = props.schemas?.[action.id]?.input?.fields ?? null;
  const ctx = useMemo(
    () => (pipeline && (workflow.links ?? []).some((l) => l.to === action.id && l.type !== "info" && !l.disabled) ? withRecord(props.ctx, inputFields ?? []) : props.ctx),
    [pipeline, workflow.links, action.id, props.ctx, inputFields],
  );
  const listEnv = {
    fields: inputFields,
    // A field of core.calculate can use the fields calculated before it.
    sequential: action.type === "core.calculate",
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
      ctx={ctx}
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
          action.join === "allSucceeded" ? (
            <>
              <b className="font-semibold text-foreground">All succeeded:</b> starts only when every incoming link is followed; if one is not (e.g. its source failed), the
              action is skipped. <b className="font-semibold text-foreground">All</b> also starts when some links were not followed.
            </>
          ) : incoming > 1 ? (
            action.join ? (
              "When several incoming links apply: wait for all, start on the first, or run once per link"
            ) : (
              `Not set: the project default applies (${effectiveJoin(undefined, props.defaultJoin)})`
            )
          ) : (
            "Only for actions with several incoming links"
          )
        }
      >
        {() => (
          <Segmented
            label="Join"
            value={action.join}
            disabled={incoming <= 1 && !action.join}
            fit
            titles={Object.fromEntries(joinModes.map((m) => [m, joinTitle(m)]))}
            options={withRaw(
              joinModes.map((m) => [
                m,
                <>
                  <JoinSymbol mode={m} />
                  {joinLabel[m]}
                </>,
              ]),
              action.join,
            )}
            onChange={(v) => set("join")(v)}
          />
        )}
      </Field>
      {/* joinTimeout applies to all and allSucceeded only; with first and each it is hidden (mockup E26). */}
      {["all", "allSucceeded"].includes(effectiveJoin(action.join, props.defaultJoin)) && (
        <Field label="Join timeout" fieldKey="joinTimeout" help="Longest wait after the first incoming link, e.g. 30m; then the action fails. Empty: no limit" problems={at("joinTimeout")}>
          {(p) => <TextInput {...p} mono value={action.joinTimeout ?? ""} onCommit={(v) => set("joinTimeout")(v || null)} />}
        </Field>
      )}
    </>
  );
  const summary = pipeline
    ? `copies ${action.copies || 1} · ${action.distribution || "copy"}` + (action.maxErrors ? ` · max errors ${action.maxErrors}` : "")
    : [
        action.timeout && "timeout", action.retry?.attempts && action.retry.attempts > 1 && `retry ${action.retry.attempts}×`, action.continueOnError && "continue on error",
        action.join && `join ${isJoinMode(action.join) ? joinName[action.join] : action.join}`,
      ]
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
      {props.innerOf && (
        <p data-testid="inner-hint" className="mx-4 mt-0 mb-2 text-2xs text-muted-foreground">
          Inner step of <b className="text-foreground">{props.innerOf}</b> in the run; the fields are those of the file, the values of the run are in the tab “Data”.
        </p>
      )}
      {d && isComposite(action.type) && (
        <p data-testid="composite-hint" className="mx-4 mt-0 mb-2 text-2xs text-muted-foreground">
          Composite action {d.plugin ? `of plugin ${compositeSource(d)}` : "of this project"} ·{" "}
          <button
            type="button"
            onClick={() => openFile(compositeFile(action.type))}
            className="cursor-pointer border-0 bg-transparent p-0 text-primary underline underline-offset-2"
          >
            Open definition
          </button>{" "}
          <kbd className="font-mono text-[10px]">{keyHint("openDefinition")}</kbd>
        </p>
      )}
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
      <ProblemList problems={rest} />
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

const joinLabel: Record<string, string> = { all: "All", allSucceeded: "All succeeded", first: "First", each: "Each" };

/** Adds a value the choices do not know (e.g. a misspelt join) as is, so that it shows and stays. */
function withRaw(options: [string, ReactNode][], value: string | undefined): [string, ReactNode][] {
  return value && !options.some(([v]) => v === value) ? [...options, [value, value]] : options;
}
