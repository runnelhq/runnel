import { useState } from "react";
import { blocksOf } from "../files";
import type { FieldChange, TriggerData, TriggerInfo } from "../forms";
import type { Problem } from "../workflow";
import { PipelineIcon, WorkflowIcon } from "./Icons";
import { Field, inputClass } from "./properties/controls";

/**
 * The fields of an after trigger in the form (mockup S74d, ADR 0035): the run it waits for
 * (workflow or pipeline by name), the states that start it as toggles and the chain of runs
 * the after triggers of the project start, with a cycle the check found.
 */

type Kind = "workflow" | "pipeline";

/** The run an after trigger waits for: with.workflow or with.pipeline. */
export function afterSource(w: Record<string, unknown>): { kind: Kind; name: string } {
  const workflow = typeof w.workflow === "string" ? w.workflow : "";
  const pipeline = typeof w.pipeline === "string" ? w.pipeline : "";
  return pipeline && !workflow ? { kind: "pipeline", name: pipeline } : { kind: "workflow", name: workflow };
}

/** The parts of the message of the check for a cycle of after triggers (model.AfterCycle, triggers/check.go). */
const cycleMessage = "runs would start each other without end: ";
const cycleTriggersText = "; remove one of the after triggers of this cycle: ";

/**
 * The cycle in a message of the check: the workflows and pipelines ("workflow a → workflow b →
 * workflow a") and the after triggers of the steps, this trigger first ("x, y or z").
 */
export function cycleOf(message: string): { nodes: Node[]; triggers: string[] } | null {
  if (!message.startsWith(cycleMessage)) return null;
  const [path, names = ""] = message.slice(cycleMessage.length).split(cycleTriggersText);
  return { nodes: path.split(" → "), triggers: names ? names.split(/, | or /) : [] };
}

export function AfterFields(props: {
  data: TriggerData;
  files: Set<string>;
  problems: Problem[];
  triggers: TriggerInfo[] | null;
  onChange: (c: FieldChange) => void;
  onOpenFile?: (path: string) => void;
}) {
  const { data } = props;
  const source = afterSource(data.with);
  const sourceProblems = props.problems.filter((p) => p.path === "$.with" || p.path === "$.with.workflow" || p.path === "$.with.pipeline");
  // A cycle the check found: the triggers of a saved cycle are not loaded on the server, so the
  // chain comes from the message.
  const cycleProblem = sourceProblems.find((p) => cycleOf(p.message));
  const cycle = cycleProblem ? cycleOf(cycleProblem.message) : null;
  const triggerFiles = blocksOf(props.files, "trigger");
  const fileOf = (name: string) => triggerFiles.find((b) => b.name === name)?.path ?? "";
  const chain: ChainInfo | null = cycle
    ? { nodes: cycle.nodes, by: cycle.nodes.slice(1).map((_, i) => ({ trigger: cycle.triggers[i] ?? "", file: fileOf(cycle.triggers[i] ?? "") })), more: [], me: 1, cycle: true }
    : props.triggers
      ? chainOf(props.triggers, data)
      : null;
  const statuses = Array.isArray(data.with.status) ? data.with.status.map(String) : [];
  return (
    <>
      <WaitFor
        source={source}
        files={props.files}
        problems={sourceProblems}
        cycle={cycle && cycleProblem ? { path: cycle.nodes.join(" → "), triggers: [...new Set(cycle.triggers)].filter((t) => t !== data.name).map((t) => ({ trigger: t, file: fileOf(t) })) } : null}
        onChange={props.onChange}
        onOpenFile={props.onOpenFile}
      />
      <Field
        label="When it ended"
        fieldKey="with.status"
        problems={props.problems.filter((p) => p.path === "$.with.status" || p.path?.startsWith("$.with.status["))}
        help="None chosen: succeeded. Runs from the editor and of error workflows start nothing."
      >
        {(f) => (
          <div role="group" aria-labelledby={f.labelId} className="flex flex-wrap gap-1.5">
            {statusChoices.map(([s, symbol]) => {
              const on = statuses.includes(s);
              return (
                <button
                  key={s}
                  type="button"
                  role="checkbox"
                  aria-checked={on}
                  onClick={() => {
                    const next = statusChoices.map(([x]) => x).filter((x) => (x === s ? !on : statuses.includes(x)));
                    props.onChange({ field: "with.status", value: next.length ? next : null });
                  }}
                  className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2 text-xs aria-checked:border-primary aria-checked:bg-accent aria-checked:text-accent-foreground"
                >
                  <span className="grid size-3.5 place-items-center rounded-sm border border-input bg-background text-[9px] text-primary">{on ? "✓" : ""}</span>
                  <span className={statusColor[s]}>{symbol}</span>
                  {s}
                </button>
              );
            })}
          </div>
        )}
      </Field>
      {chain && source.name && <Chain chain={chain} triggers={props.triggers ?? []} onOpenFile={props.onOpenFile} />}
    </>
  );
}

const statusChoices: [status: string, symbol: string][] = [
  ["succeeded", "✔"],
  ["failed", "✖"],
  ["cancelled", "■"],
];

const statusColor: Record<string, string> = { succeeded: "text-status-success", failed: "text-status-failed", cancelled: "text-muted-foreground" };

/** What the trigger waits for: workflow or pipeline, then the name (like the target, ADR 0032). */
function WaitFor(props: {
  source: { kind: Kind; name: string };
  files: Set<string>;
  problems: Problem[];
  /** A cycle the check found: its path and the other after triggers in it. */
  cycle: { path: string; triggers: Link[] } | null;
  onChange: (c: FieldChange) => void;
  onOpenFile?: (path: string) => void;
}) {
  const { source } = props;
  // The kind chosen before a name: written with the name.
  const [chosen, setChosen] = useState<Kind | null>(null);
  const kind = chosen ?? source.kind;
  const blocks = blocksOf(props.files, kind);
  const name = kind === source.kind ? source.name : "";
  const file = blocks.find((b) => b.name === name)?.path;
  const { cycle } = props;
  const field = `with.${kind}`;
  return (
    <Field label="Wait for" fieldKey={field} required problems={props.problems.filter((p) => !cycleOf(p.message))}>
      {(f) => (
        <>
          <div className="flex gap-1.5">
            <div role="radiogroup" aria-label="Kind of run" className="inline-flex shrink-0 rounded-md bg-muted p-0.5">
              {(["workflow", "pipeline"] as const).map((k) => (
                <button
                  key={k}
                  type="button"
                  role="radio"
                  aria-checked={k === kind}
                  onClick={() => setChosen(k === source.kind ? null : k)}
                  className="inline-flex h-6.5 cursor-pointer items-center gap-1 rounded-sm border-0 bg-transparent px-2 text-xs text-muted-foreground aria-checked:bg-background aria-checked:text-foreground aria-checked:shadow-sm"
                >
                  {k === "workflow" ? <WorkflowIcon width={14} height={14} /> : <PipelineIcon width={14} height={14} />}
                  {k === "workflow" ? "Workflow" : "Pipeline"}
                </button>
              ))}
            </div>
            <select
              id={f.id}
              value={name}
              onChange={(e) => {
                if (!e.target.value) return;
                setChosen(null);
                props.onChange({ field, value: e.target.value });
              }}
              className={inputClass(f.invalid || !!cycle, true) + " min-w-0 cursor-pointer"}
            >
              {!name && <option value="">{kind === "workflow" ? "Choose a workflow" : "Choose a pipeline"}</option>}
              {name && !file && <option value={name}>{name} (not found)</option>}
              {blocks.map((b) => (
                <option key={b.path} value={b.name}>
                  {b.folder ? `${b.name} · ${b.folder}/` : b.name}
                </option>
              ))}
            </select>
            {props.onOpenFile && file && (
              <button
                type="button"
                onClick={() => props.onOpenFile!(file)}
                className="inline-flex h-7.5 shrink-0 cursor-pointer items-center rounded-md border border-input bg-background px-2 text-2xs font-medium hover:bg-muted"
              >
                Open
              </button>
            )}
          </div>
          {cycle && (
            <div role="alert" className="mt-1.5 flex gap-2 rounded-md bg-danger-soft px-2.5 py-2 text-2xs text-destructive" data-testid="after-cycle">
              <span>✖</span>
              <span>
                <b className="font-semibold">Runs would start each other without end:</b> {cycle.path}. Remove one of the after triggers of this cycle: this one
                {cycle.triggers.map((e, i) => (
                  <span key={e.trigger}>
                    {i === cycle.triggers.length - 1 ? " or " : ", "}
                    <TriggerLink edge={e} onOpenFile={props.onOpenFile} />
                  </span>
                ))}
                .
              </span>
            </div>
          )}
        </>
      )}
    </Field>
  );
}

/** A trigger by name; it opens its file. */
function TriggerLink(props: { edge: Link; onOpenFile?: (path: string) => void }) {
  if (!props.onOpenFile || !props.edge.file) return <span className="font-mono">{props.edge.trigger}</span>;
  return (
    <button type="button" onClick={() => props.onOpenFile!(props.edge.file)} className="cursor-pointer border-0 bg-transparent p-0 font-mono text-2xs text-primary underline underline-offset-2">
      {props.edge.trigger}
    </button>
  );
}

/** A workflow or pipeline in a chain: "workflow import". */
type Node = string;

/** A trigger by name and its file ("" if unknown). */
interface Link {
  trigger: string;
  file: string;
}

/** An enabled after trigger: a run of from that ends starts to. */
interface Edge extends Link {
  from: Node;
  to: Node;
}

/** A chain of runs: nodes[i] starts nodes[i+1] through by[i]; me is the target of the trigger in the form. */
export interface ChainInfo {
  nodes: Node[];
  by: Link[];
  /** Other after triggers that also start from the node before them. */
  more: number[];
  me: number;
  /** The chain ends where it began: a cycle (the check reports it). */
  cycle: boolean;
}

const node = (kind: string, name: string): Node => `${kind} ${name}`;

/** The most runs in a chain (triggers.MaxChain). */
const maxChain = 10;

/**
 * chainOf finds the chain of runs the after triggers of the project start around the trigger
 * of the form: the saved triggers of the server, the trigger of the form with its current
 * fields instead of its saved ones. Where several triggers start from one run, the first by
 * name continues the chain; more counts the others.
 */
export function chainOf(triggers: TriggerInfo[], data: TriggerData): ChainInfo | null {
  const source = afterSource(data.with);
  const target = data.workflow ? node("workflow", data.workflow) : data.pipeline ? node("pipeline", data.pipeline) : null;
  if (!source.name || !target) return null;
  const self: Edge = { from: node(source.kind, source.name), to: target, trigger: data.name, file: "" };
  const edges = triggers
    .filter((t) => t.type === "after" && t.enabled && t.after && t.name !== data.name && (t.workflow || t.pipeline))
    .map((t) => ({
      from: t.after!.pipeline && !t.after!.workflow ? node("pipeline", t.after!.pipeline) : node("workflow", t.after!.workflow ?? ""),
      to: t.workflow ? node("workflow", t.workflow) : node("pipeline", t.pipeline!),
      trigger: t.name,
      file: t.file,
    }))
    .sort((a, b) => a.trigger.localeCompare(b.trigger));
  if (data.enabled !== false) edges.push(self);
  const after = (n: Node) => edges.filter((e) => e.from === n);
  const before = (n: Node) => edges.filter((e) => e.to === n && e !== self);

  // Forward from the target of the trigger; a node seen before closes a cycle.
  const nodes = [self.from, self.to];
  const by: Link[] = [self];
  const more = [after(self.from).filter((e) => e !== self).length];
  let cycle = self.from === self.to;
  while (!cycle && nodes.length < maxChain + 1) {
    const next = after(nodes[nodes.length - 1]);
    if (next.length === 0) break;
    nodes.push(next[0].to);
    by.push(next[0]);
    more.push(next.length - 1);
    cycle = nodes.indexOf(next[0].to) < nodes.length - 1;
  }
  if (cycle && nodes[nodes.length - 1] === self.from) return { nodes, by, more, me: 1, cycle };
  // Back from the run the trigger waits for, while no run repeats.
  let me = 1;
  while (nodes.length < maxChain + 1) {
    const prev = before(nodes[0]);
    if (prev.length === 0 || nodes.includes(prev[0].from)) break;
    nodes.unshift(prev[0].from);
    by.unshift(prev[0]);
    more.unshift(after(prev[0].from).length - 1);
    me++;
  }
  return { nodes, by, more, me, cycle };
}

/** The chain of runs (mockup S74d): the target of this trigger highlighted, a cycle in red. */
function Chain(props: { chain: ChainInfo; triggers: TriggerInfo[]; onOpenFile?: (path: string) => void }) {
  const { nodes, by, more, me, cycle } = props.chain;
  const head = nodes[0];
  const [headKind, headName] = [head.slice(0, head.indexOf(" ")), head.slice(head.indexOf(" ") + 1)];
  const starters = props.triggers.filter((t) => t.type !== "after" && t.enabled && (headKind === "workflow" ? t.workflow : t.pipeline) === headName);
  return (
    <div className="mx-4 mb-3 rounded-md border border-border bg-muted px-2.5 py-2 text-2xs text-muted-foreground" data-testid="after-chain">
      <b className="font-semibold text-foreground">Chain of runs</b> – {cycle ? "a cycle" : "started by triggers of this project, at most 10 runs"}
      <div className="mt-1.5 flex flex-wrap items-center gap-1">
        {nodes.map((n, i) => (
          <span key={i} className="inline-flex items-center gap-1">
            {i > 0 && (
              <>
                <span aria-hidden="true">→</span>
                <TriggerLink edge={by[i - 1]} onOpenFile={props.onOpenFile} />
                {(more[i - 1] ?? 0) > 0 && <span className="font-mono">+{more[i - 1]}</span>}
                <span aria-hidden="true">→</span>
              </>
            )}
            <Step node={n} me={i === me} bad={cycle} />
          </span>
        ))}
        {cycle && <span aria-label="again">↻</span>}
      </div>
      {!cycle && (
        <div className="mt-1.5">
          <span className="font-mono">{headName}</span>{" "}
          {starters.length === 0 ? (
            "is started by no other trigger of this project"
          ) : (
            <>
              starts from{" "}
              {starters.map((t, i) => (
                <span key={t.name}>
                  {i > 0 && (i === starters.length - 1 ? " and " : ", ")}
                  <TriggerLink edge={{ trigger: t.name, file: t.file }} onOpenFile={props.onOpenFile} /> ({t.type})
                </span>
              ))}
            </>
          )}
        </div>
      )}
    </div>
  );
}

function Step(props: { node: Node; me: boolean; bad: boolean }) {
  const kind = props.node.slice(0, props.node.indexOf(" "));
  const name = props.node.slice(props.node.indexOf(" ") + 1);
  return (
    <span
      data-me={props.me || undefined}
      className={
        "inline-flex h-5.5 items-center gap-1 rounded-sm border px-1.5 font-mono text-2xs " +
        (props.bad ? "border-destructive bg-danger-soft text-destructive" : props.me ? "border-primary bg-accent text-accent-foreground" : "border-border bg-background text-foreground") +
        (props.me ? " font-semibold" : "")
      }
    >
      {kind === "pipeline" ? <PipelineIcon width={12} height={12} /> : <WorkflowIcon width={12} height={12} />}
      {name}
    </span>
  );
}
