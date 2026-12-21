import { isExecutor, namedOutputs, type ExecutorOutput } from "../../mapping";
import type { Action, Problem, Workflow } from "../../workflow";
import type { ReactNode } from "react";
import { inputClass, Section } from "./controls";
import type { FieldValue } from "./types";

/** What the outputs of an executor that name a target pass on (mockup S56b, state executor). */
const notes: Record<Exclude<ExecutorOutput, "main">, string> = {
  results: "a record per run",
  rows: "from to-result",
  outputs: "of the workflow",
};

/**
 * The outputs of an executor (mockup S56b, state executor): results chooses a data link for a record per run, rows
 * one for the records from core.to-result of a pipeline, outputs one for the outputs of a workflow; every other data
 * link gets the records unchanged (main), failed runs go to the error links.
 */
export function ExecutorOutputs(props: {
  workflow: Workflow;
  action: Action;
  at: (field: string, name?: string) => Problem[];
  set: (field: string) => (v: FieldValue) => void;
}) {
  if (!isExecutor(props.action.type)) return null;
  const named = namedOutputs(props.action.type);
  const problems = named.flatMap((o) => props.at(`with.${o}`, o));
  const links = (props.workflow.links ?? []).filter((l) => l.from === props.action.id && !l.disabled);
  const data = links.filter((l) => l.type !== "error" && l.type !== "info").map((l) => l.to);
  const errors = links.filter((l) => l.type === "error").map((l) => l.to);
  const target = (o: string) => (typeof props.action.with?.[o] === "string" ? (props.action.with[o] as string) : "");
  const main = data.filter((to) => named.every((o) => target(o) !== to));
  const none = <span className="text-muted-foreground">none</span>;
  return (
    <Section title="Outputs" summary="labels on the links">
      <div data-testid="executor-outputs" className="mx-4 mt-0 mb-3 rounded-md border border-border text-xs">
        {named.map((o) => (
          <Row key={o} name={o} note={notes[o]} field={`with.${o}`}>
            <TargetSelect output={o} value={target(o)} data={data} invalid={props.at(`with.${o}`, o).length > 0} onSet={props.set(`with.${o}`)} />
          </Row>
        ))}
        <Row name="main" note="records unchanged">
          <span className="font-mono text-muted-foreground">{main.length > 0 ? main.join(", ") : none}</span>
        </Row>
        <Row name="✖ error" note="failed runs" error>
          <span className="font-mono text-muted-foreground">{errors.length > 0 ? errors.join(", ") : none}</span>
        </Row>
      </div>
      {problems.map((p, i) => (
        <p key={i} role="alert" className="mx-4 mt-0 mb-2 text-2xs text-destructive">
          {p.message}
        </p>
      ))}
      <p className="mx-4 mt-0 mb-3 rounded-md bg-muted px-2.5 py-2 text-2xs text-muted-foreground">
        {named.join(" and ")} name a target as in core.switch; every other data link gets the records unchanged (main) once their run has succeeded. The
        canvas shows the output on each link; choosing it on a link sets these fields.
      </p>
    </Section>
  );
}

function Row(props: { name: string; note: string; error?: boolean; field?: string; children: ReactNode }) {
  return (
    <div role="row" data-field={props.field} className="grid min-h-9 grid-cols-[76px_1fr] items-center gap-2 border-b border-border px-2.5 py-1 last:border-b-0">
      <span className="font-mono text-2xs font-semibold" style={props.error ? { color: "var(--link-failure)" } : undefined}>
        {props.name}
        <small className="block font-sans text-[10px] font-normal text-muted-foreground">{props.note}</small>
      </span>
      <div className="min-w-0">{props.children}</div>
    </div>
  );
}

/** The data link of an output: one of the targets of the data links, or none. */
function TargetSelect(props: { output: string; value: string; data: string[]; invalid: boolean; onSet: (v: FieldValue) => void }) {
  const { value, data } = props;
  return (
    <select
      aria-label={`Output ${props.output}`}
      value={value}
      aria-invalid={props.invalid}
      onChange={(e) => props.onSet(e.target.value || null)}
      className={inputClass(props.invalid, true) + " cursor-pointer font-mono"}
    >
      <option value="">No link</option>
      {value && !data.includes(value) && <option value={value}>{value} (no data link)</option>}
      {data.map((to) => (
        <option key={to} value={to}>
          {to}
        </option>
      ))}
    </select>
  );
}
