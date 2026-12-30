import type { RunView } from "../../run";
import { ago } from "../SecretField";
import { ExternalIcon, PlayIcon } from "../Icons";
import { Button, TextButton } from "../ui/Button";
import { Empty } from "../ui/Empty";
import { keyHint } from "../../shortcuts";

/** Before the first run in the editor. */
export function NoRun(props: { onRun: () => void }) {
  return (
    <Empty
      title="No run yet"
      action={
        <Button small icon={<PlayIcon width={13} height={13} className="text-status-success" />} keys={keyHint("run")} tooltip="Run the workflow" onClick={props.onRun}>
          Run workflow
        </Button>
      }
    >
      Run the workflow ({keyHint("run")}) to see the data of each step: what reached it and what it returned. Select a step on the canvas to show its data here.
    </Empty>
  );
}

/** A run whose data the server does not keep (a run of the history). */
export function NotKept(props: { onShowInLog: () => void }) {
  return (
    <Empty
      title="No data kept for this run"
      action={
        <Button small icon={<ExternalIcon width={12} height={12} />} onClick={props.onShowInLog}>
          Show in Log
        </Button>
      }
    >
      The data of each step is kept only for the last run started in the editor, until the next run or a restart of the server. Runs in the history keep status, duration,
      error and log.
    </Empty>
  );
}

/** The run the data is from, with a link to it in Runs. */
export function RunLink(props: { run: RunView; onOpenRuns: () => void }) {
  return (
    <span className="inline-flex items-center gap-1 text-2xs text-muted-foreground">
      Run
      <TextButton mono tooltip="Open this run in Runs" onClick={props.onOpenRuns}>
        {props.run.id.slice(0, 12)}
      </TextButton>
      {[props.run.environment, props.run.history?.trigger, ago(new Date(props.run.started).toISOString())].filter(Boolean).map((t) => ` · ${t}`)}
      <ExternalIcon width={11} height={11} />
    </span>
  );
}
