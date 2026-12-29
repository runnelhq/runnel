import { type ReactNode, useId } from "react";
import type { RunState } from "../run";
import { Badge } from "./fileview/controls";
import { ActionIcon, EmptyStateIcon } from "./Icons";

const labels: Record<RunState, string> = { read: "Read only", save: "Read and save", empty: "Start empty" };

/** The symbols of core.get-state and core.set-state, and an empty bookmark. */
function StateIcon({ state, size }: { state: RunState; size: number }) {
  if (state === "empty") return <EmptyStateIcon width={size} height={size} />;
  return <ActionIcon known type={state === "save" ? "core.set-state" : "core.get-state"} width={size} height={size} />;
}

function explain(state: RunState, environment: string): ReactNode {
  switch (state) {
    case "read":
      return "Uses the values that earlier runs have stored. This run stores nothing.";
    case "save":
      return (
        <>
          Like a run of a trigger: when it succeeds, its values are{" "}
          <b className="font-semibold text-foreground">stored{environment ? ` for the environment ${environment}` : ""}</b>, and the next runs go on from
          there.
        </>
      );
    case "empty":
      return "As if the workflow had never run, e.g. to try the first load. This run stores nothing.";
  }
}

/** What a run does with the state of the project (mockup S104c1), in the run dialog. */
export function RunStateChoice(props: { value: RunState; environment: string; onChange: (state: RunState) => void }) {
  const id = useId();
  return (
    <div className="mt-4 mb-3">
      <div id={`${id}-label`} className="mb-1 flex items-baseline text-xs font-medium text-foreground">
        State
        <span className="ml-auto font-mono text-[10px] font-normal text-muted-foreground" aria-hidden="true">
          state
        </span>
      </div>
      <div role="radiogroup" aria-labelledby={`${id}-label`} aria-describedby={`${id}-help`} className="grid grid-cols-3 rounded-md bg-muted p-0.5">
        {(["read", "save", "empty"] as const).map((s) => (
          <button
            key={s}
            type="button"
            role="radio"
            aria-checked={s === props.value}
            onClick={() => props.onChange(s)}
            className="inline-flex h-6.5 cursor-pointer items-center justify-center gap-1.5 rounded-sm border-0 bg-transparent px-2 text-xs text-muted-foreground aria-checked:bg-background aria-checked:font-medium aria-checked:text-foreground aria-checked:shadow-sm"
          >
            <StateIcon state={s} size={14} />
            {labels[s]}
          </button>
        ))}
      </div>
      <div id={`${id}-help`} className="mt-2 grid min-h-9 grid-cols-[16px_1fr] gap-2 text-xs">
        <StateIcon state={props.value} size={16} />
        <span>{explain(props.value, props.environment)}</span>
      </div>
    </div>
  );
}

/** Next to Run while the remembered choice is not the default: F5 runs without the dialog. */
export function RunStateBadge(props: { state: RunState; onClick: () => void }) {
  if (props.state === "read") return null;
  const save = props.state === "save";
  return (
    <Badge
      testId="run-state"
      tone={save ? "accent" : undefined}
      title={`${save ? "Run stores the values of the state when it succeeds" : "Run starts with an empty state and stores nothing"}; click to change it`}
      onClick={props.onClick}
    >
      <StateIcon state={props.state} size={12} />
      {save ? "Saves state" : "Empty state"}
    </Badge>
  );
}
