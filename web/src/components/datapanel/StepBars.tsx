import type { ReactNode } from "react";
import { JoinSymbol } from "../../join";
import type { LinkOutcome } from "../../links";
import type { StepData } from "../../stepdata";
import { entriesSummary, joinText } from "./data";
import { label, segment } from "./styles";
import { Stepper, Strip } from "./ui";

/** The incoming links of a step with several (or a loop link) and the one that started it (mockup E23d, state join). */
export function IncomingLinks(props: { actionId: string; join: string; incoming: LinkOutcome[]; by?: LinkOutcome; row: (o: LinkOutcome, started?: boolean) => ReactNode }) {
  const { actionId, join, incoming, by, row } = props;
  return (
    <div data-testid="incoming-links" className="shrink-0 border-b border-border px-3 pt-1.5 pb-2">
      <div className="flex h-5.5 items-center gap-2 text-2xs text-muted-foreground">
        <span className={label}>Incoming links</span>
        <span className="inline-flex items-baseline font-mono text-foreground">
          <JoinSymbol mode={join} className="mr-1 text-[11px]" />
          join: {join}
        </span>
        <span>– {joinText[join] ?? ""}</span>
      </div>
      {[...incoming].sort((a, b) => Number(b === by) - Number(a === by)).map((o) => row(o, o === by))}
      {by && (
        <div className="mt-1 text-2xs text-muted-foreground">
          In <span className="font-mono">with:</span> of <span className="font-mono">{actionId}</span>, <span className="font-mono text-expression">result</span> is the result of{" "}
          <span className="font-mono">{by.from}</span>, the step whose link started it.
        </div>
      )}
    </div>
  );
}

/** The runs of a loop and the entries of forEach of a step, to choose the one shown. */
export function EntryBar(props: { base: StepData; entryNo?: number; failedEntry?: number; choose: (p: { run?: number; entry?: number }) => void }) {
  const { base, entryNo, failedEntry, choose } = props;
  const entries = base.entries ?? [];
  return (
    <div className="flex h-9 shrink-0 items-center gap-2.5 border-b border-border px-3 text-xs whitespace-nowrap text-muted-foreground">
      {base.runs > 1 && <Stepper what="Run" n={base.run} of={base.runs} onChoose={(r) => choose({ run: r, entry: undefined })} />}
      {entries.length > 0 && (
        <>
          <div role="group" aria-label="Show" className="inline-flex gap-0.5 rounded-md border border-border bg-muted p-0.5">
            <button type="button" aria-pressed={!entryNo} onClick={() => choose({ entry: 0 })} className={segment}>
              All entries
            </button>
            <button type="button" aria-pressed={!!entryNo} onClick={() => choose({ entry: entryNo ?? failedEntry ?? 1 })} className={segment}>
              Entry
            </button>
          </div>
          {entryNo && <Stepper what="Entry" n={entryNo} of={entries.length} onChoose={(e) => choose({ entry: e })} />}
          <Strip entries={entries} current={entryNo} onChoose={(e) => choose({ entry: e })} />
          <span className="flex-1" />
          <span data-testid="entries-summary">
            {entriesSummary(entries)}
          </span>
        </>
      )}
    </div>
  );
}
