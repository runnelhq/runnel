import { outcomeText, reasonText, type LinkOutcome } from "../../links";
import { OutcomeSign } from "../LinkEdge";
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
