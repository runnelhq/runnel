import { openFile } from "../../reference";
import { ago } from "../SecretField";
import { CloseIcon } from "../Icons";
import type { CallViewState } from "./useCallView";

/**
 * The bar above the canvas of a composite action that shows a call from a run (mockup E44a, state
 * inner): the run and its workflow, the call to show (executions and entries of forEach) and
 * "Close run".
 */
export function CallBar(props: { call: CallViewState; onOpenRuns: (workflow: string) => void }) {
  const { view, choices, choose, close } = props.call;
  if (!view) return null;
  const last = view.chain[view.chain.length - 1];
  const at = Math.max(
    0,
    choices.findIndex((c) => c.run === last.run && c.entry === last.entry),
  );
  const many = choices.some((c) => c.run > 1);
  const text = (c: { run: number; entry: number }) => [many && `run ${c.run}`, c.entry > 0 && `entry ${c.entry}`].filter(Boolean).join(" · ") || "the only call";
  const linkButton = "cursor-pointer border-0 bg-transparent p-0 font-mono text-xs text-primary underline underline-offset-2";
  return (
    <div data-testid="call-bar" className="flex min-h-10 shrink-0 items-center gap-2.5 border-b border-border bg-accent px-4 py-1.5 text-xs whitespace-nowrap">
      <span className="font-bold text-primary">i</span>
      <span className="min-w-0 truncate">
        Run{" "}
        <button type="button" title="Open the runs of the workflow" onClick={() => props.onOpenRuns(view.workflow)} className={linkButton}>
          {view.runId.slice(0, 12)}
        </button>{" "}
        of{" "}
        <button type="button" title="Open the workflow" onClick={() => openFile(view.workflow)} className={linkButton}>
          {view.workflow.split("/").pop()}
        </button>
        {[view.environment, ago(new Date(view.started).toISOString())].filter(Boolean).map((t) => ` · ${t}`)}
        {view.chain.length > 1 && <span className="text-muted-foreground"> · in {view.chain.slice(0, -1).map((c) => c.action).join(" / ")}</span>}
      </span>
      <span className="flex-1" />
      <label className="flex items-center gap-1.5">
        Call
        <span className="inline-flex h-6 items-center gap-1.5 rounded-md border border-input bg-background pl-2">
          <b className="font-mono">{last.action}</b>
          <span className="text-muted-foreground">·</span>
          <select
            aria-label="Call"
            value={at}
            disabled={choices.length < 2}
            onChange={(e) => choose(choices[Number(e.target.value)])}
            className="h-full cursor-pointer rounded-md border-0 bg-transparent pr-1 text-xs disabled:cursor-default"
          >
            {choices.map((c, i) => (
              <option key={`${c.run}:${c.entry}`} value={i}>
                {i + 1} of {choices.length}
                {choices.length > 1 ? ` – ${text(c)}` : ""}
              </option>
            ))}
          </select>
        </span>
      </label>
      <button
        type="button"
        onClick={close}
        className="flex h-6 cursor-pointer items-center gap-1 rounded-md border-0 bg-transparent px-2 text-xs text-muted-foreground hover:bg-background hover:text-foreground"
      >
        <CloseIcon width={12} height={12} />
        Close run
      </button>
    </div>
  );
}
