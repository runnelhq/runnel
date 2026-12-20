import type { ReactNode } from "react";
import { allSucceededSkip, type RunView } from "../../run";
import { effectiveJoin, JoinChip } from "../../join";
import type { Workflow } from "../../workflow";
import type { LinkOutcome } from "../../links";
import { LinkRow } from "../LinkResults";
import { Empty } from "./ui";

type Action = NonNullable<Workflow["actions"]>[number];

/**
 * A step the run skipped (mockup E23d, E26): why, with its incoming links and what became of its outgoing ones,
 * and the steps that ran instead.
 */
export function SkippedStep(props: {
  actionId: string;
  action?: Action;
  run: RunView;
  outcomes: LinkOutcome[];
  incoming: LinkOutcome[];
  ran: string[];
  defaultJoin?: string;
  row: (o: LinkOutcome) => ReactNode;
  onShowLink?: (index: number) => void;
  onSelect: (id: string) => void;
}) {
  const { actionId, action, run, outcomes, incoming, ran, row } = props;
  const act = run.actions[actionId];
  const outgoing = outcomes.filter((o) => o.from === actionId);
  const others = outgoing.flatMap((o) => outcomes.filter((x) => x.to === o.to && x.from !== actionId && x.result === "followed"));
  // Skipped by join allSucceeded (mockup E26): the reason of the engine; for runs from the history,
  // which keep no reason, the join and a link that was not followed tell it.
  const notAll = act?.reason
    ? act.reason === allSucceededSkip
    : effectiveJoin(action?.join, props.defaultJoin) === "allSucceeded" && incoming.some((o) => o.result === "not followed" || o.result === "not evaluated");
  // A link whose source ended after the step was skipped fired too late (by the times of the run).
  const late = (o: LinkOutcome) => o.result === "followed" && act?.finished !== undefined && (run.actions[o.from]?.finished ?? 0) > act.finished;
  const hint = "To start it when some links are not followed, set Join to All.";
  return (
    <Empty icon="–" title={notAll ? "Not run: an incoming link was not followed" : "Not run: no incoming link was followed"} wide>
      {notAll ? (
        <p className="mt-0 mb-1">
          With <JoinChip mode="allSucceeded" /> the step starts only when every incoming link is followed. It was skipped as soon as one was not:
        </p>
      ) : (
        <p className="mt-0 mb-1">A step runs when one of its incoming links is followed. In this run:</p>
      )}
      <div className="mt-1 mb-3 rounded-md border border-border bg-card px-3 py-0.5">
        {notAll
          ? [...incoming]
              .sort((a, b) => Number(a.result === "followed") - Number(b.result === "followed"))
              .map((o) => <LinkRow key={o.index} outcome={o} wide ignored={late(o)} join joinTimeout={action?.joinTimeout} onShow={(i) => props.onShowLink?.(i)} />)
          : incoming.map((o) => row(o))}
      </div>
      {notAll && outgoing.length === 0 && <p className="mt-0 mb-2.5">{hint}</p>}
      {outgoing.length > 0 && (
        <p className="mt-0 mb-2.5">
          {outgoing.length === 1 ? "Its outgoing link " : "Its outgoing links "}
          {outgoing.map((o, i) => (
            <span key={o.index}>
              {i > 0 && ", "}
              <span className="font-mono">
                {o.from} → {o.to}
              </span>
            </span>
          ))}{" "}
          {outgoing.length === 1 ? "was" : "were"} therefore not evaluated (–)
          {others.map((x) => (
            <span key={x.index}>
              ; <span className="font-mono">{x.to}</span> still ran through{" "}
              <span className="font-mono">
                {x.from} → {x.to}
              </span>
            </span>
          ))}
          .{notAll && ` ${hint}`}
        </p>
      )}
      <p className="m-0">
        Without a run there is no input or output.
        {ran.length > 0 && " Data shows the steps that ran: "}
        {ran.map((id, i) => (
          <span key={id}>
            {i > 0 && ", "}
            <button type="button" onClick={() => props.onSelect(id)} className="cursor-pointer border-0 bg-transparent p-0 text-xs text-primary underline underline-offset-2">
              {id}
            </button>
          </span>
        ))}
        {ran.length > 0 && "."}
      </p>
    </Empty>
  );
}
