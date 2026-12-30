import { useEffect, useMemo, useRef } from "react";
import { useCatalog, type Schema } from "../catalog";
import { stepsKey, type Action } from "../workflow";
import { pluginInMessage } from "../plugins";
import { exprContext, useReference, withRecord, type ExprContext } from "../expressions";
import type { FieldValue, PropertiesProps } from "./properties/types";
import { Field, ProblemList, ReadOnly, Section, TextInput } from "./properties/controls";
import { LinkProperties, PipelineLinkProperties } from "./properties/LinkProperties";
import { SchemaField, useDeclaredParameters } from "./properties/SchemaField";
import { ForEachSection, TransformExecution, WorkflowExecution } from "./properties/Execution";
import { ActionHead } from "./properties/ActionHead";
import { executionSummary, listEnvOf, problemsAt, scriptContext } from "./properties/actionFields";
import { LastRun } from "./properties/RunResults";
import { FieldsSection, IdField, IncomingFields, LookupData, OpenHelp } from "./properties/ActionSections";
import { PipelineProperties, WorkflowProperties } from "./properties/FileProperties";
import { NoteProperties } from "./properties/NoteProperties";
import { CompositeHead } from "./properties/CompositeHead";
import { CallerParts, InsideMapping, mappingControl, MappingParts } from "./properties/MappingSections";
import { mappingParts, originOf, ownSection } from "../mapping";
import { ExecutorOutputs } from "./properties/ExecutorOutputs";
import { usePropertiesWidth } from "../panels";
import { ResizeHandle } from "./Splitter";
import { CloseButton } from "./CloseButton";
import { isOncePerRun } from "../rules";

/**
 * Properties (mockup design/mockups/e7-properties.html) of the selected action – ID,
 * description, the configuration as a form generated from the JSON Schema of the
 * descriptor (ADR 0014) and the execution settings –, of the selected link, or of the
 * workflow when nothing is selected. Changes apply after a short pause or when leaving
 * the field; problems reported by the server appear at their field.
 */
export function PropertiesPanel(props: PropertiesProps) {
  const { workflow, selected, focus, problems } = props;
  const actions = selected.actions;
  const index = actions.length === 1 && !selected.notes?.length ? (workflow.actions ?? []).findIndex((a) => a.id === actions[0]) : -1;
  const action = index >= 0 ? workflow.actions![index] : undefined;
  const link = actions.length === 0 && !selected.notes?.length && selected.links.length === 1 ? selected.links[0] : undefined;
  const notes = selected.notes ?? [];
  const note = actions.length + selected.links.length === 0 && notes.length === 1 ? workflow.notes?.[notes[0]] : undefined;
  const count = actions.length + selected.links.length + notes.length;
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
        <CloseButton size="panel" label="Hide properties" onClick={props.onHide} />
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
        ) : note ? (
          <NoteProperties key={`note:${notes[0]}`} note={note} index={notes[0]} problems={problems} onSet={(fields) => props.onSetNote?.(notes[0], fields)} />
        ) : count > 1 ? (
          <p className="mx-4 my-4 text-xs text-muted-foreground">
            {count} elements selected. Select one {workflow.kind === "pipeline" ? "transform" : "action"}, note or link to see its properties.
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
  const { at, used } = problemsAt(own, base);
  const ids = new Set((workflow.actions ?? []).map((a) => a.id));
  const incoming = (workflow.links ?? []).filter((l) => l.to === action.id && !l.disabled).length;
  const schema = d?.schema;
  // The fields of an input transform that can detect them have their own section (S46).
  const detect = pipeline && !!d?.detectFields;
  // Transforms with lookup data show its source and limit in a section of their own (mockup S23b).
  const lookup = pipeline && !!d?.infoInput;
  const all = Object.entries(schema?.properties ?? {}).filter(([name]) => !(detect && name === "fields"));
  // A mapping has its pipeline as a choice and its renames in sections of their own (mockup S56b).
  // core.from-result has no configuration; its callers and their fields have sections of their own (mockup S56b, state open).
  // An executor has its outputs in a section of their own (mockup S56b, state executor).
  const { mapping, runs, fromResult } = mappingParts(pipeline, action.type);
  const config = all.filter(([name]) => !(lookup && name === "maxRecords") && !ownSection(action, pipeline, name));

  const declared = useDeclaredParameters(action);
  // A transform with incoming data links gets record in its expressions, with the fields
  // of the incoming records where the check knows them (as for runnel-field).
  const inputFields = props.schemas?.[action.id]?.input?.fields ?? null;
  const ctx = useMemo(() => {
    if (!pipeline) return props.ctx;
    const from = (workflow.links ?? []).filter((l) => l.to === action.id && l.type !== "info" && !l.disabled).map((l) => l.from);
    return from.length > 0 ? withRecord(props.ctx, inputFields ?? [], [...new Set(from)]) : props.ctx;
  }, [pipeline, workflow.links, action.id, props.ctx, inputFields]);
  const listEnv = listEnvOf(workflow, action, props.schemas);
  const field = ([name, s]: [string, Schema]) =>
    (runs && mappingControl({ name, schema: s, action, at, set, from: originOf(props.path, action.id) })) || (
      <SchemaField
        script={scriptContext(action, pipeline, name, listEnv.fields)}
        key={name}
        name={name}
        schema={s}
        required={schema?.required?.includes(name) ?? false}
        value={action.with?.[name]}
        problems={at(`with.${name}`, name)}
        // Fields evaluated once per run have no record (S79, E33).
        ctx={isOncePerRun(action.type, name) ? props.ctx : ctx}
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
  const summary = executionSummary(action, pipeline);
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
      <ActionHead {...props} action={action} d={d} pipeline={pipeline} blocked={blocked} />
      <LastRun {...props} id={action.id} />
      {mapping && <InsideMapping run={props.run} id={action.id} path={props.path} />}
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
      {fromResult && <CallerParts path={props.path} origin={props.origin} />}
      {d && !fromResult && (
        <Section title="Configuration">
          {configFields.length > 0 ? (
            configFields
          ) : (
            <p className="mx-4 mt-0 mb-3 text-xs text-muted-foreground">This {pipeline ? "transform" : "action"} has no configuration.</p>
          )}
        </Section>
      )}
      {runs && (
        <MappingParts
          outputs={<ExecutorOutputs workflow={workflow} action={action} at={at} set={set} />}
          outgoing={mapping}
          with={action.with}
          schema={schema}
          schemas={props.schemas?.[action.id]}
          env={{ ...listEnv, ctx }}
          at={at}
          onSetList={props.onSetList && ((f, l) => props.onSetList!(action.id, f, l))}
          onSetTexts={props.onSetTexts && ((f, t) => props.onSetTexts!(action.id, f, t))}
        />
      )}
      {detect && (
        <FieldsSection value={action.with?.fields} problems={at("with.fields", "fields")} onDetect={props.onDetectFields && (() => props.onDetectFields!(action.id))} />
      )}
      {!pipeline && <ForEachSection action={action} at={at} set={set} ctx={props.ctx} />}
      <Section title="Execution" summary={summary || "defaults"}>
        {pipeline ? (
          <TransformExecution action={action} parallel={d ? !!d.parallel : true} outgoing={outgoing} at={at} set={set} />
        ) : (
          <WorkflowExecution action={action} incoming={incoming} defaultJoin={props.defaultJoin} at={at} set={set} />
        )}
      </Section>
      {d && props.onHelp && <OpenHelp onOpen={() => props.onHelp!(action.id)} />}
      {pipeline && <IncomingFields workflow={workflow} action={action} schemas={props.schemas} />}
    </div>
  );
}
