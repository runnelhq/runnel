import type { ReactNode } from "react";
import { effectiveJoin } from "../../join";
import type { LinkOutcome } from "../../links";
import type { RunView } from "../../run";
import { keyPath, plural, type StepData, type StepSummary } from "../../stepdata";
import type { Workflow } from "../../workflow";
import type { DataPanelProps } from "../DataPanel";
import { CompositeIcon, BracesIcon } from "../Icons";
import { ColumnSplit } from "../Splitter";
import { notRunEntries, stepLines } from "./data";
import { ErrorPane, StepLog } from "./ErrorPane";
import { InputPane } from "./InputPane";
import { OutputPane } from "./OutputPane";
import { EntryBar, IncomingLinks } from "./StepBars";
import { smallButton } from "./styles";
import { Empty } from "./ui";

/** The data of a step that ran: its links, entries and runs, input, output or error, and its log (mockup E23). */
export function StepBody(props: {
  panel: DataPanelProps;
  run: RunView;
  actionId: string;
  type: string;
  action?: NonNullable<Workflow["actions"]>[number];
  summary: StepSummary;
  base: StepData;
  entry: StepData | null;
  entryNo?: number;
  failedEntry?: number;
  choose: (p: { run?: number; entry?: number }) => void;
  incoming: LinkOutcome[];
  row: (o: LinkOutcome, started?: boolean) => ReactNode;
  headOf: (status: string, durationMs: number | undefined, extra?: ReactNode, d?: StepData, open?: ReactNode) => ReactNode;
}) {
  const { panel, run, actionId, type, action, summary, base, entry, entryNo, failedEntry, choose, incoming, row, headOf } = props;
  const shown = entryNo && entry?.entry === entryNo ? entry : entryNo ? null : base;
  const entries = base.entries ?? [];
  const notRun = notRunEntries(entries);
  const extra = entries.length > 0 && (base.status === "failed" && failedEntry ? `entry ${failedEntry} of ${entries.length} failed` : `for each · ${plural(entries.length, "entry", "entries")}`);
  const resultBase = keyPath("results", actionId);
  const outBase = entryNo ? `${resultBase}.output.items[${entryNo - 1}]` : `${resultBase}.output`;
  const failed = shown && (shown.entryStatus ?? shown.status) === "failed" && !!shown.error;
  const lines = stepLines(run.log, actionId, entryNo);
  // A step with several incoming links (or a loop link) names the link that started it (mockup E23d, state join).
  const by = base.startedBy !== undefined ? panel.links?.links.get(base.startedBy) : undefined;
  // A composite action of the project: its steps with the data of this execution or entry (mockup E44a, state inner).
  const openCall = summary.calls && panel.onOpenCall && type.startsWith("project.") && (
    <button
      type="button"
      title="Open the composite action with the data of its steps in this run"
      onClick={() => panel.onOpenCall!(actionId, type, base.run, entryNo ?? (entries.length > 0 ? (failedEntry ?? 1) : 0))}
      className={smallButton}
    >
      <CompositeIcon width={12} height={12} />
      Open definition
    </button>
  );
  const byText = by && `${by.from} → ${by.to}`;
  const joined = incoming.length > 1 || incoming.some((o) => o.loop);
  const join = effectiveJoin(action?.join, panel.defaultJoin);
  return (
    <>
      {headOf(base.status, base.durationMs, [extra, byText && `started by ${byText}`].filter(Boolean).join(" · ") || undefined, shown ?? base, openCall)}
      {joined && <IncomingLinks actionId={actionId} join={join} incoming={incoming} by={by} row={row} />}
      {(entries.length > 0 || base.runs > 1) && <EntryBar base={base} entryNo={entryNo} failedEntry={failedEntry} choose={choose} />}
      {!shown ? (
        <Empty icon={<BracesIcon width={20} height={20} />} title="Loading…" />
      ) : (
        <ColumnSplit storageKey="runnel.layout.dataSplit" defaultWidth={340} className="min-h-0 flex-1">
          <InputPane key={`${actionId}|${entryNo}`} data={shown} entryMode={!!entryNo} environment={run.environment} forEach={entries.length > 0} />
          <div className="flex min-h-0 min-w-0 flex-col border-l border-border">
            {failed ? (
              <ErrorPane id={actionId} data={shown} entry={entryNo} notRun={notRun} />
            ) : (
              <OutputPane key={outBase} data={shown} base={outBase} entryMode={!!entryNo} />
            )}
          </div>
        </ColumnSplit>
      )}
      <StepLog key={`${actionId}|${entryNo}|${!!failed}`} lines={lines} open={!!failed} entry={entryNo} onShowInLog={() => panel.onShowInLog(actionId)} />
    </>
  );
}
