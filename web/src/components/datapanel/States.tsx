import type { RunView } from "../../run";
import { ago } from "../SecretField";
import { BracesIcon, ExternalIcon, HistoryIcon, PlayIcon } from "../Icons";
import { smallButton } from "./styles";
import { Empty } from "./ui";
import { keyHint } from "../../shortcuts";

/** Before the first run in the editor. */
export function NoRun(props: { onRun: () => void }) {
  return (
    <Empty icon={<BracesIcon width={20} height={20} />} title="No run yet">
      <p className="mt-0 mb-2.5">
        Run the workflow ({keyHint("run")}) to see the data of each step: what reached it and what it returned. Select a step on the canvas to show its data here.
      </p>
      <button type="button" onClick={props.onRun} className={smallButton.replace("h-5.5", "h-7") + " px-2.5 text-xs"}>
        <PlayIcon width={13} height={13} className="text-status-success" />
        Run <kbd className="font-mono text-[10px] opacity-75">F5</kbd>
      </button>
    </Empty>
  );
}

/** A run whose data the server does not keep (a run of the history). */
export function NotKept(props: { onShowInLog: () => void }) {
  return (
    <Empty icon={<HistoryIcon width={20} height={20} />} title="No data kept for this run">
      <p className="mt-0 mb-2.5">
        The data of each step is kept only for the last run started in the editor, until the next run or a restart of the server. Runs in the history keep status, duration,
        error and log.
      </p>
      <button type="button" onClick={props.onShowInLog} className={smallButton}>
        <ExternalIcon width={12} height={12} />
        Show in Log
      </button>
    </Empty>
  );
}

/** The run the data is from, with a link to it in Runs. */
export function RunLink(props: { run: RunView; onOpenRuns: () => void }) {
  return (
    <span className="inline-flex items-center gap-1 text-2xs text-muted-foreground">
      Run
      <button type="button" title="Open this run in Runs" onClick={props.onOpenRuns} className="cursor-pointer border-0 bg-transparent p-0 font-mono text-2xs text-primary underline underline-offset-2">
        {props.run.id.slice(0, 12)}
      </button>
      {[props.run.environment, props.run.history?.trigger, ago(new Date(props.run.started).toISOString())].filter(Boolean).map((t) => ` · ${t}`)}
      <ExternalIcon width={11} height={11} />
    </span>
  );
}
