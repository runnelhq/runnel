import { executorType } from "../../mapping";
import type { Action, Problem, Workflow } from "../../workflow";
import type { ReactNode } from "react";
import { inputClass, Section } from "./controls";
import type { FieldValue } from "./types";

/**
 * The outputs of a pipeline executor (mockup S56b, state executor): rows chooses the data link for the records from
 * core.to-result, every other data link gets the records unchanged (main), failed runs go to the error links.
 */
export function ExecutorOutputs(props: { workflow: Workflow; action: Action; at: (field: string, name?: string) => Problem[]; onSet: (v: FieldValue) => void }) {
  if (props.action.type !== executorType) return null;
  const problems = props.at("with.rows", "rows");
  const links = (props.workflow.links ?? []).filter((l) => l.from === props.action.id && !l.disabled);
  const data = links.filter((l) => l.type !== "error" && l.type !== "info").map((l) => l.to);
  const errors = links.filter((l) => l.type === "error").map((l) => l.to);
  const rows = typeof props.action.with?.rows === "string" ? props.action.with.rows : "";
  const main = data.filter((to) => to !== rows);
  const none = <span className="text-muted-foreground">none</span>;
  const invalid = problems.length > 0;
  return (
    <Section title="Outputs" summary="labels on the links">
      <div data-testid="executor-outputs" className="mx-4 mt-0 mb-3 rounded-md border border-border text-xs">
        <Row name="rows" note="from to-result" field="with.rows">
          <select
            aria-label="Output rows"
            value={rows}
            aria-invalid={invalid}
            onChange={(e) => props.onSet(e.target.value || null)}
            className={inputClass(invalid, true) + " cursor-pointer font-mono"}
          >
            <option value="">No link</option>
            {rows && !data.includes(rows) && <option value={rows}>{rows} (no data link)</option>}
            {data.map((to) => (
              <option key={to} value={to}>
                {to}
              </option>
            ))}
          </select>
        </Row>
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
        rows names a target as in core.switch; every other data link gets the records unchanged (main) once their run has succeeded. The canvas shows the
        output on each link; choosing it on a link sets this field.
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
