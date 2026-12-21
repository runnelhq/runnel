import { useEffect, useState } from "react";
import { outcomeText, reasonText, type LinkOutcome } from "../../links";
import { blockName } from "../../files";
import { fetchStep } from "../../stepdata";
import { formatDuration } from "../../run";
import type { Counts } from "../../runtypes";
import { OutcomeSign } from "../LinkKinds";
import type { PropertiesProps } from "./types";

const outcomeLook: Record<string, string> = {
  followed: "bg-success-soft text-success",
  "not followed": "bg-muted text-foreground",
  "not evaluated": "bg-muted text-muted-foreground",
};

/** The result of a link in the run shown (mockup E23d, states link and history), with "Show details" for its card. */
export function LinkRun(props: PropertiesProps & { index: number }) {
  const o: LinkOutcome | undefined = props.links?.links.get(props.index);
  if (!o?.result || !props.run) return null;
  const [sign, text] = outcomeText[o.result];
  const derived = props.links!.derived;
  const where = props.run.history ? `in run ${props.run.id.slice(0, 12)}` : "in the last run";
  const joinTimeout = props.workflow.actions?.find((a) => a.id === o.to)?.joinTimeout;
  return (
    <div data-testid="link-run" className={"mx-4 mt-0 mb-2.5 rounded-md px-2.5 py-2 text-xs " + outcomeLook[o.result]}>
      <b>
        {sign === "⊘" ? <OutcomeSign /> : sign} {text} {where}
      </b>
      <div className="mt-0.5 text-2xs text-muted-foreground">
        {derived && o.kind === "expression" ? (
          "Derived from the status of the steps; the value of the condition is not kept for runs from the history."
        ) : o.reason === "condition" && o.value !== undefined ? (
          <>
            Condition <span className="font-mono">= {String(o.value)}</span> · <span className="font-mono">{o.from}</span> {o.source?.status}
          </>
        ) : (
          reasonText(o, joinTimeout)
        )}
      </div>
      {!derived && props.onShowLink && (
        <div className="mt-1 flex gap-3 text-2xs">
          <button type="button" onClick={() => props.onShowLink!(props.index)} className="cursor-pointer border-0 bg-transparent p-0 text-2xs text-foreground underline">
            Show details
          </button>
        </div>
      )}
    </div>
  );
}

const lastRunText: Record<string, string> = {
  running: "Running",
  waiting: "Waiting for further incoming links",
  succeeded: "Succeeded in the last run",
  failed: "Failed in the last run",
  cancelled: "Cancelled in the last run",
  skipped: "Skipped in the last run",
};

/** The look of the result of an action: colours and sign by status. */
const statusLook: Record<string, [string, string]> = {
  failed: ["bg-danger-soft text-destructive", "✖ "],
  succeeded: ["bg-success-soft text-success", "✔ "],
  skipped: ["bg-muted text-muted-foreground", "– "],
};

/** The link that started a step with several incoming links (mockup E23d, state join), asked for once the run ended. */
function useStartedBy(props: PropertiesProps & { id: string }, incoming: LinkOutcome[]) {
  const status = props.run?.actions[props.id]?.status;
  const ask = !props.links?.derived && incoming.length > 1 && (status === "succeeded" || status === "failed") ? props.run!.id : null;
  const [startedBy, setStartedBy] = useState<{ key: string; index?: number } | null>(null);
  useEffect(() => {
    if (!ask) return;
    let live = true;
    fetchStep(ask, props.id).then(
      (d) => live && setStartedBy({ key: ask + props.id, index: d.startedBy }),
      () => undefined,
    );
    return () => {
      live = false;
    };
  }, [ask, props.id]);
  return startedBy?.key === ask + props.id && startedBy.index !== undefined ? props.links?.links.get(startedBy.index) : undefined;
}

/** Result of the action in the current or last run, with a jump to its lines in the log (mockup E8). */
export function LastRun(props: PropertiesProps & { id: string }) {
  const a = props.run?.actions[props.id];
  const incoming = [...(props.links?.links.values() ?? [])].filter((o) => o.to === props.id && !o.disabled);
  const by = useStartedBy(props, incoming);
  const notFollowed = incoming.find((o) => o.result === "not followed") ?? incoming.find((o) => o.result === "not evaluated");
  if (!a || a.status === "pending") return null;
  const [look, sign] = statusLook[a.status] ?? ["bg-muted text-foreground", ""];
  return (
    <div data-testid="last-run" className={"mx-4 mt-0 mb-2.5 rounded-md px-2.5 py-2 text-xs " + look}>
      <b>
        {sign}
        {props.run?.history
          ? lastRunText[a.status].replace("in the last run", props.run.history.mapping ? `in run ${props.run.id.slice(0, 12)}` : "in this run")
          : lastRunText[a.status]}
      </b>
      {a.durationMs !== undefined && ` after ${formatDuration(a.durationMs)}`}
      {a.error && <div className="mt-0.5 font-mono text-2xs text-foreground">{a.error}</div>}
      {/* The reason of the engine when it is not the usual one, e.g. of join allSucceeded (mockup E26). */}
      {a.status === "skipped" && a.reason && a.reason !== "no incoming link applies" && (
        <div data-testid="skip-reason" className="mt-0.5 font-mono text-2xs text-muted-foreground">
          {a.reason}
        </div>
      )}
      {by && (
        <div data-testid="started-by" className="mt-0.5 text-2xs text-muted-foreground">
          Started by{" "}
          <span className="font-mono">
            {by.from} → {by.to}
          </span>
        </div>
      )}
      {a.status === "skipped" && notFollowed && <SkippedBy link={notFollowed} />}
      {a.counts && <RunCounts counts={a.counts} />}
      {/* A mapping: the run of its pipeline; inside it: the mapping it ran in (mockup S56b, states run and inner). */}
      {a.mapping && (
        <div data-testid="mapping-run" className="mt-1 font-mono text-2xs text-muted-foreground">
          run of {a.mapping.pipeline} {a.mapping.runId.slice(0, 12)}
        </div>
      )}
      {props.run?.history?.mapping && (
        <div data-testid="mapping-of" className="mt-1 font-mono text-2xs text-muted-foreground">
          inside the mapping {props.run.history.mapping.action} of {blockName(props.run.history.mapping.path)}
        </div>
      )}
      <RunLinks {...props} status={a.status} />
    </div>
  );
}

/** The incoming link that was not followed, the reason a step was skipped. */
function SkippedBy({ link }: { link: LinkOutcome }) {
  return (
    <div data-testid="skipped-by" className="mt-0.5 text-2xs text-muted-foreground">
      {link.result === "not followed" ? <OutcomeSign /> : "–"}{" "}
      <span className="font-mono">
        {link.from} → {link.to}
      </span>{" "}
      {outcomeText[link.result!][1].toLowerCase()}: {link.reason === "status" ? `${link.from} ${link.source?.status}` : reasonText(link)}
    </div>
  );
}

/** The records a transform read and wrote, with lookup records and those sent to error links. */
function RunCounts({ counts }: { counts: Counts }) {
  return (
    <div data-testid="run-counts" className={"mt-1.5 grid gap-1 text-2xs text-muted-foreground " + (counts.info ? "grid-cols-4" : "grid-cols-3")}>
      {counts.info ? (
        // Lookup data over the info link (mockup S23b, state "run").
        <div>
          <b className="block font-mono text-sm text-foreground tabular-nums">{counts.info.toLocaleString("en-US")}</b>lookup records
        </div>
      ) : null}
      <div>
        <b className="block font-mono text-sm text-foreground tabular-nums">{counts.read}</b>read
      </div>
      <div>
        <b className="block font-mono text-sm text-foreground tabular-nums">{counts.written}</b>written
      </div>
      {counts.errors ? (
        <div>
          <b className="block font-mono text-sm text-destructive tabular-nums">✖ {counts.errors}</b>to error links
        </div>
      ) : null}
    </div>
  );
}

/** "Show data" (not for runs from the history or while running) and "Show in log". */
function RunLinks(props: PropertiesProps & { id: string; status: string }) {
  const { status } = props;
  return (
    <div className="mt-1 flex gap-3 text-2xs">
      {props.onShowData && !props.run?.history && status !== "running" && status !== "waiting" && (
        <button type="button" onClick={() => props.onShowData!(props.id)} className={"cursor-pointer border-0 bg-transparent p-0 text-2xs underline " + (status === "skipped" ? "text-inherit" : "text-foreground")}>
          Show data
        </button>
      )}
      {props.onShowInLog && (status !== "skipped" || !props.onShowData || props.run?.history) && (
        <button type="button" onClick={() => props.onShowInLog!(props.id)} className="cursor-pointer border-0 bg-transparent p-0 text-2xs text-foreground underline">
          Show in log
        </button>
      )}
    </div>
  );
}

/** The result of the run shown with the links counted by result (mockup E23d, state canvas). */
export function WorkflowRun(props: PropertiesProps) {
  const run = props.run;
  if (!run || run.status === "running" || !props.links) return null;
  const all = [...props.links.links.values()];
  const counts = (["followed", "not followed", "not evaluated"] as const).map((r) => [r, all.filter((o) => o.result === r).length] as const);
  const look = run.status === "succeeded" ? "bg-success-soft text-success" : run.status === "failed" ? "bg-danger-soft text-destructive" : "bg-muted text-foreground";
  const sign = run.status === "succeeded" ? "✔" : run.status === "failed" ? "✖" : "■";
  const status = run.status[0].toUpperCase() + run.status.slice(1);
  return (
    <div data-testid="workflow-run" className={"mx-4 mt-0 mb-2.5 rounded-md px-2.5 py-2 text-xs " + look}>
      <b>
        {sign} {status} {run.history ? "in this run" : "in the last run"}
      </b>
      {run.durationMs !== undefined && ` after ${formatDuration(run.durationMs)}`}
      <table aria-label={run.history ? "Links in this run" : "Links in the last run"} className="mt-1 border-collapse text-2xs text-foreground">
        <tbody>
          {counts.map(([r, n]) => (
            <tr key={r}>
              <td className="py-px pr-2.5">
                {r === "not followed" ? <OutcomeSign /> : outcomeText[r][0]} {outcomeText[r][1]}
              </td>
              <td className="py-px font-mono">
                {n} {n === 1 ? "link" : "links"}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {props.onShowInLog && (
        <div className="mt-1 flex gap-3 text-2xs">
          <button type="button" onClick={() => props.onShowInLog!("")} className="cursor-pointer border-0 bg-transparent p-0 text-2xs text-foreground underline">
            Show in log
          </button>
        </div>
      )}
    </div>
  );
}
