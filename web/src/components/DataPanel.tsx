import type { ReactNode } from "react";
import type { RunView } from "../run";
import type { CallRef, StepData, StepSummary } from "../stepdata";
import type { Workflow } from "../workflow";
import type { LinkOutcome, LinkResults } from "../links";
import { LinkRow } from "./LinkResults";
import { BracesIcon } from "./Icons";
import { SkippedStep } from "./datapanel/Skipped";
import { NoRun, NotKept, RunLink } from "./datapanel/States";
import { StepBody } from "./datapanel/StepBody";
import { Empty, Head } from "./datapanel/ui";
import { useStepData } from "./datapanel/useStepData";

/** The steps with data of a run; steps is null when the server keeps none for it. */
export interface StepsState {
  runId: string;
  steps: StepSummary[] | null;
  /** The results of the links (E23d); null when the server keeps none. */
  links?: LinkOutcome[] | null;
}

/** What the tab "Data" shows and what it can do. */
export interface DataPanelProps {
  workflow: Workflow;
  run: RunView | null;
  steps: StepsState | null;
  links?: LinkResults | null;
  /** Selects a link on the canvas and opens the card of its result. */
  onShowLink?: (index: number) => void;
  actionId: string | null;
  onSelect: (id: string) => void;
  onRun: () => void;
  onShowInLog: (id: string) => void;
  onOpenRuns: () => void;
  /** settings.defaultJoin of project.yaml, the join of steps without one (mockup E26). */
  defaultJoin?: string;
  /** The steps are those inside a call of a composite action (mockup E44a, state inner): the call and its step. */
  call?: { chain: CallRef[]; action: string; type: string };
  /** Opens the file of a composite action with the call shown (mockup E44a, state inner). */
  onOpenCall?: (actionId: string, type: string, run: number, entry: number) => void;
}

/**
 * The tab "Data" below the canvas (mockup design/mockups/e23-step-data.html): for the step chosen on the canvas,
 * what reached it in the last run started in the editor (Input) and what it returned (Output as tree, table or
 * JSON), with the path of a value for expressions, its log lines, the entries of forEach and the runs of a loop.
 */
export function DataPanel(props: DataPanelProps) {
  const { run, actionId, steps } = props;
  const { summary, choose, entryNo, base, entry, failedEntry } = useStepData(run, steps, actionId, props.call?.chain);

  const box = (content: ReactNode) => (
    <div data-testid="data" className="flex min-h-0 flex-1 flex-col border-t border-border">
      {content}
    </div>
  );
  if (!run) return box(<NoRun onRun={props.onRun} />);
  if (run.status === "running") return box(<Empty icon={<BracesIcon width={20} height={20} />} title="The run has not ended yet">The data of each step shows here when it has ended.</Empty>);
  if (!actionId) return box(<Empty icon={<BracesIcon width={20} height={20} />} title="No step selected">Select a step on the canvas to show its data here.</Empty>);
  const type = props.workflow.actions?.find((a) => a.id === actionId)?.type ?? "";
  const act = run.actions[actionId];
  const headOf = (status: string, durationMs: number | undefined, extra?: ReactNode, d?: StepData, open?: ReactNode) => (
    <Head
      id={actionId}
      type={type}
      status={status}
      durationMs={durationMs}
      data={d}
      retries={props.workflow.actions?.find((a) => a.id === actionId)?.retry?.attempts}
      extra={extra}
      call={props.call}
      runLink={
        <>
          {open}
          <RunLink run={run} onOpenRuns={props.onOpenRuns} />
        </>
      }
    />
  );
  const ran = (steps?.steps ?? []).filter((s) => s.status !== "skipped").map((s) => s.actionId);
  // The incoming and outgoing links of the step with their results (mockup E23d).
  const action = props.workflow.actions?.find((a) => a.id === actionId);
  const outcomes = [...(props.links?.links.values() ?? [])].filter((o) => !o.disabled);
  const incoming = outcomes.filter((o) => o.to === actionId);
  const row = (o: LinkOutcome, started?: boolean) => (
    <LinkRow key={o.index} outcome={o} started={started} join={incoming.length > 1} joinTimeout={action?.joinTimeout} onShow={(i) => props.onShowLink?.(i)} />
  );

  if (steps?.runId === run.id && steps.steps === null) {
    return box(
      <>
        {headOf(act?.status ?? "succeeded", act?.durationMs)}
        <NotKept onShowInLog={() => props.onShowInLog(actionId)} />
      </>,
    );
  }
  if (act?.status === "skipped" || summary?.status === "skipped") {
    return box(
      <>
        {headOf("skipped", undefined)}
        <SkippedStep actionId={actionId} action={action} run={run} outcomes={outcomes} incoming={incoming} ran={ran} defaultJoin={props.defaultJoin} row={row} onShowLink={props.onShowLink} onSelect={props.onSelect} />
      </>,
    );
  }
  if (!summary) {
    return box(
      <>
        {headOf(act?.status ?? "skipped", act?.durationMs)}
        <Empty icon={<BracesIcon width={20} height={20} />} title={steps ? "No data for this step" : "Loading…"}>
          {steps ? "The step has no data in this run." : null}
        </Empty>
      </>,
    );
  }
  if (!base || base.actionId !== actionId) return box(<Empty icon={<BracesIcon width={20} height={20} />} title="Loading…" />);

  return box(
    <StepBody
      panel={props}
      run={run}
      actionId={actionId}
      type={type}
      action={action}
      summary={summary}
      base={base}
      entry={entry}
      entryNo={entryNo}
      failedEntry={failedEntry}
      choose={choose}
      incoming={incoming}
      row={row}
      headOf={headOf}
    />,
  );
}
