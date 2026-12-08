import { useState } from "react";
import type { Problem } from "../../workflow";
import { PipelineIcon, WorkflowIcon } from "../Icons";
import type { ExprContext } from "../../expressions";
import type { FieldValue, OnErrorChoices, PropertiesProps } from "./types";
import { Check, Field, inputClass, problemsAt, Section, TextInput } from "./controls";
import { MaxErrorsField } from "./Execution";
import { WorkflowRun } from "./RunResults";
import { EntrySection } from "./Entries";

/** Properties of the workflow when nothing is selected (mockup E7, state "workflow"). */
export function WorkflowProperties(props: PropertiesProps & { ctx: ExprContext }) {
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
      <FileName name={workflow.name} />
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

/** Properties of the pipeline when nothing is selected: name, description, settings, parameters. */
export function PipelineProperties(props: PropertiesProps & { ctx: ExprContext }) {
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
      <FileName name={workflow.name} />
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

/** The name of a workflow or pipeline: its file name (ADR 0032), changed by renaming the file. */
function FileName(props: { name?: string }) {
  return (
    <Field label="Name" fieldKey="name" help="The name of the file; rename it in the explorer">
      {() => <div className="flex h-7.5 items-center rounded-md border border-dashed border-border px-2 font-mono text-xs text-muted-foreground">{props.name ?? ""}</div>}
    </Field>
  );
}

/**
 * settings.onError (ADR 0027, S72b): the workflow started when a run fails, as a choice of the
 * workflows of the project by name (ADR 0032), with their folder. In project.yaml empty means none; in a workflow or pipeline empty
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
  const workflows = (choices?.workflows ?? []).filter((w) => w.path !== choices?.self);
  const options = value && !(own && value === "none") && !workflows.some((w) => w.name === value) ? [{ name: value, path: "", folder: "" }, ...workflows] : workflows;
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
            <option key={w.path || w.name} value={w.name}>
              {w.folder ? `${w.name} · ${w.folder}/` : w.name}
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
