import { useState } from "react";
import type { RunView } from "../../run";
import { keyPath, plural, type StepData } from "../../stepdata";
import { ChevronIcon, CopyIcon } from "../Icons";
import { ranges } from "./data";
import { copy, smallButton } from "./styles";
import { Note, PaneHead } from "./ui";

export function ErrorPane(props: { id: string; data: StepData; entry?: number; notRun: number[] }) {
  const err = keyPath("results", props.id);
  return (
    <>
      <PaneHead title="Error" sub={props.entry ? `entry ${props.entry}` : "of the step"}>
        <button type="button" title="Copy the error" onClick={() => copy(props.data.error ?? "")} className={smallButton}>
          <CopyIcon width={12} height={12} />
          Copy
        </button>
      </PaneHead>
      <div data-testid="data-error" className="min-h-0 flex-1 overflow-auto border-t border-border">
        <Note tone="err">
          <b className="font-semibold break-words text-destructive">{props.data.error}</b>
          <div className="mt-1.5 text-muted-foreground">
            No output: the step failed.
            {props.notRun.length > 0 && ` ${props.notRun.length === 1 ? "Entry" : "Entries"} ${ranges(props.notRun)} did not run (continueOnEntryError is off).`}
          </div>
        </Note>
        <Note tone="info">
          In expressions the error is <span className="font-mono text-expression">{err}.error</span>
          {props.entry ? (
            <>
              ; each entry in <span className="font-mono text-expression">{`${err}.output.items[${props.entry - 1}].error`}</span>
            </>
          ) : null}
          .
        </Note>
      </div>
    </>
  );
}

export function StepLog(props: { lines: RunView["log"]; open: boolean; entry?: number; onShowInLog: () => void }) {
  const [open, setOpen] = useState(props.open);
  return (
    <div data-testid="data-log" className="shrink-0 border-t border-border">
      <div className="flex h-7 items-center gap-1.5 px-3 text-2xs text-muted-foreground">
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="inline-flex cursor-pointer items-center gap-1.5 border-0 bg-transparent p-0 text-2xs text-muted-foreground">
          <ChevronIcon open={open} width={11} height={11} />
          <b className="font-medium text-foreground">Log of this step</b>
          {props.entry ? ` · entry ${props.entry}` : ""} · {plural(props.lines.length, "line")}
        </button>
        <button type="button" onClick={props.onShowInLog} className="ml-auto cursor-pointer border-0 bg-transparent p-0 text-2xs text-primary underline underline-offset-2">
          Show in Log
        </button>
      </div>
      {open && (
        <div className="max-h-33 overflow-auto">
          {props.lines.map((l, i) => (
            <div key={i} className={"grid min-h-5.5 grid-cols-[88px_44px_1fr] items-center gap-2 px-3 font-mono text-2xs whitespace-nowrap " + (l.level === "error" ? "bg-danger-soft" : "")}>
              <span className="text-muted-foreground">{l.time.slice(11, 23)}</span>
              <span className={"font-semibold " + (l.level === "error" ? "text-destructive" : l.level === "warn" ? "text-warning" : l.level === "debug" ? "text-muted-foreground" : "")}>{l.level}</span>
              <span title={l.message} className="truncate">
                {l.message}
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
