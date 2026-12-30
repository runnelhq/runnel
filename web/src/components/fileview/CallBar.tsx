import { openFile } from "../../reference";
import { ago } from "../SecretField";
import { CloseIcon } from "../Icons";
import type { CallViewState } from "./useCallView";
import { Button, TextButton } from "../ui/Button";
import { Select } from "../ui/Select";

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
  return (
    <div data-testid="call-bar" className="flex min-h-10 shrink-0 items-center gap-2.5 border-b border-border bg-accent px-4 py-1.5 text-xs whitespace-nowrap">
      <span className="font-bold text-primary">i</span>
      <span className="min-w-0 truncate">
        Run{" "}
        <TextButton mono tooltip="Open the runs of the workflow" onClick={() => props.onOpenRuns(view.workflow)}>
          {view.runId.slice(0, 12)}
        </TextButton>{" "}
        of{" "}
        <TextButton mono tooltip="Open the workflow" onClick={() => openFile(view.workflow)}>
          {view.workflow.split("/").pop()}
        </TextButton>
        {[view.environment, ago(new Date(view.started).toISOString())].filter(Boolean).map((t) => ` · ${t}`)}
        {view.chain.length > 1 && <span className="text-muted-foreground"> · in {view.chain.slice(0, -1).map((c) => c.action).join(" / ")}</span>}
      </span>
      <span className="flex-1" />
      <span>Call</span>
      <b className="font-mono">{last.action}</b>
      <Select
        label="Call"
        size="small"
        value={String(at)}
        disabled={choices.length < 2}
        options={choices.map((c, i) => ({ value: String(i), label: `${i + 1} of ${choices.length}`, hint: choices.length > 1 ? text(c) : undefined }))}
        onChange={(v) => choose(choices[Number(v)])}
        className="w-44"
      />
      <Button small kind="ghost" icon={<CloseIcon width={12} height={12} />} onClick={close}>
        Close run
      </Button>
    </div>
  );
}
