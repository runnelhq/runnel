import type { ReactNode } from "react";
import type { TryResult } from "../../tryit";
import { Note } from "../datapanel/ui";
import { Tree } from "../datapanel/Tree";
import { PartRow } from "../LinkResults";
import { CopyIcon, LockIcon } from "../Icons";
import type { Trial } from "../TryPanel";
import { keptText, missingKey, valueNotes } from "./text";
import { mono } from "./ui";
import { Button } from "../ui/Button";
import { tip } from "../ui/Tooltip";

type Replace = (from: number, to: number, text: string) => void;

const Pill = (props: { text: string }) => (
  <span className="inline-flex h-4.5 items-center rounded-full border border-border bg-muted px-1.75 font-mono text-2xs font-semibold text-muted-foreground">{props.text}</span>
);

function SectionHead(props: { title: string; right?: ReactNode }) {
  return (
    <div className="mt-1 flex items-center gap-2">
      <span className="label-caps">{props.title}</span>
      {props.right && <span className="ml-auto text-2xs text-muted-foreground">{props.right}</span>}
    </div>
  );
}

/** A text with the masked secrets (***) shown with a lock. */
function Masked(props: { text: string; secrets: boolean }) {
  if (!props.secrets || !props.text.includes("***")) return <>{props.text}</>;
  return (
    <>
      {props.text.split("***").flatMap((s, i) => [
        ...(i > 0
          ? [
              <span key={i} className="inline-flex items-center gap-0.75 text-muted-foreground" {...tip("Secrets show as ***")}>
                <LockIcon width={12} height={12} />
                ***
              </span>,
            ]
          : []),
        s,
      ])}
    </>
  );
}

/** The error of the expression with where it is, the keys of the value and a fix to replace with. */
function ResultError(props: { trial: Trial; result: TryResult; onReplace: Replace }) {
  const t = props.trial;
  const r = props.result;
  const err = r.error!;
  const syntax = err.kind === "syntax";
  const fix = t.marks[0]?.fix;
  const missing = missingKey(err);
  return (
    <>
      <div className="flex items-center gap-2">
        <span className="label-caps">Result</span>
        <Pill text="error" />
      </div>
      <Note tone="err" flat className="rounded-md" testId="try-error">
        <b className="font-semibold text-status-failed">
          {syntax ? "Syntax error" : "Error"} at line {err.line}, column {err.column}
          {r.afterVariables ? " (after variables)" : ""}:
        </b>{" "}
        {t.hint ?? err.message}
        {missing && (
          <>
            <br />
            The value has no key {mono(missing)}; its keys are {err.keys!.map((k, i) => [i > 0 ? ", " : "", mono(k)])}.
          </>
        )}
        {fix && (
          <div className="mt-1.5 flex gap-1.5">
            <Button small onClick={() => props.onReplace(t.marks[0].from, t.marks[0].to, fix)}>
              Replace with {fix}
            </Button>
          </div>
        )}
      </Note>
      {syntax && (
        <>
          <div className="rounded-md border border-border bg-card px-2.5 py-2 text-xs text-muted-foreground italic">No value: the expression cannot be read.</div>
          <SectionHead title="Parts" />
          <div className="text-2xs text-muted-foreground">Shown as soon as the expression can be read.</div>
        </>
      )}
    </>
  );
}

/** The value of the expression with its type. */
function ResultValue(props: { result: TryResult; link: boolean; secrets: boolean }) {
  const r = props.result;
  const v = r.value;
  const ty = r.type ?? "null";
  const container = ty === "list" || ty === "object";
  return (
    <>
      <div className="flex items-center gap-2">
        <span className="label-caps">Result</span>
        <Pill text={ty} />
        <span className="truncate text-2xs text-muted-foreground">{valueNotes(r, props.link)}</span>
        <Button
          small
          icon={<CopyIcon width={12} height={12} />}
          tooltip="Copy the value"
          onClick={() => void navigator.clipboard?.writeText(typeof v === "string" ? v : JSON.stringify(v, null, 2))}
          className="ml-auto"
        >
          Copy
        </Button>
      </div>
      <div
        data-testid="try-value"
        className={
          "rounded-md border border-border bg-card font-mono text-sm [overflow-wrap:anywhere] " +
          (container ? "max-h-45 overflow-auto py-1" : "px-2.5 py-2 ") +
          (ty === "boolean" || ty === "integer" || ty === "number" ? "font-semibold text-expression" : ty === "null" ? "text-muted-foreground" : "")
        }
      >
        {container ? (
          <Tree value={v} cuts={[]} selected={null} base="" onSelect={() => undefined} open={[]} label="Result" />
        ) : typeof v === "string" ? (
          <Masked text={v} secrets={props.secrets} />
        ) : (
          String(v ?? "null")
        )}
      </div>
    </>
  );
}

/** The notes on the test data and the warnings of the server, below the result. */
function DataNotes(props: { trial: Trial; result: TryResult | null; secrets: boolean }) {
  const t = props.trial;
  const r = props.result;
  const warn = (kind: string) => r?.warnings?.filter((w) => w.kind === kind) ?? [];
  const cut = t.cutUsed[0];
  return (
    <>
      {cut && (
        <Note tone="warn" flat className="rounded-md" testId="try-cut">
          <b className="font-semibold">Test data cut:</b> in the last run {mono(cut)} was larger than the editor keeps (1 MB per step) {keptText(r?.warnings, cut)}. The run used all of it,
          so the result may differ from the run.
        </Note>
      )}
      {warn("result").length > 0 && (
        <Note tone="warn" flat className="rounded-md">
          Result larger than 64 KB – shown up to 64 KB. Copy copies the part shown.
        </Note>
      )}
      {warn("dropped").map((w) => (
        <Note key={w.path} tone="warn" flat className="rounded-md">
          The last run kept no data of {mono(w.path?.replace(/^results\./, ""))} (limit of the data of a run); its result is empty here.
        </Note>
      ))}
      {props.secrets && (
        <Note tone="info" flat className="rounded-md" testId="try-secret">
          <span className="inline-flex items-center gap-1">
            <LockIcon width={11} height={11} />
            {mono("${secret:…}")}
          </span>{" "}
          is never resolved when trying: it shows as ***. The run gets the value from the secret store of the environment.
        </Note>
      )}
    </>
  );
}

/** What a run would do with the result, below the parts. */
function RunNotes(props: { trial: Trial; result: TryResult | null; owner?: string }) {
  const t = props.trial;
  const ok = !!props.result && !t.failure;
  const err = props.result?.error;
  const warn = (kind: string) => props.result?.warnings?.some((w) => w.kind === kind);
  const ownEnv = t.src.environment || "the default environment";
  return (
    <>
      {warn("notRun") && (
        <Note tone="info" flat className="rounded-md">
          {mono(t.field?.action)} did not run in the last run; the test data is that of the steps that ran.
        </Note>
      )}
      {warn("env") && (
        <Note tone="info" flat className="rounded-md">
          {mono("${env:…}")} is empty when trying: environment variables of the server are not used. Add {mono("env")} to own data to try a value.
        </Note>
      )}
      {ok && err?.kind === "runtime" && (
        <Note tone="info" flat className="rounded-md">
          {t.source === "run" ? <>With this data the run would fail at {mono(props.owner)} with the same error.</> : <>A run with this data would fail with the same error.</>} Use{" "}
          {mono("?.")} or {mono("coalesce(…)")} for values that may be missing.
        </Note>
      )}
      {ok && !err && (
        <Note tone="info" flat className="rounded-md">
          {t.source === "run" ? (
            <>
              {mono("today()")} and {mono("now()")} give the time of trying, not of the run. The run would get the same value for this step if the data stays the same.
            </>
          ) : (
            <>
              Names not in the data are empty ({mono("nil")}), as in a run where the value is missing. {mono("${…}")} takes the values of {ownEnv}.
            </>
          )}
        </Note>
      )}
    </>
  );
}

/** The result of "Try it" (mockup E25): the value or error, notes on the test data, the parts and what a run would do. */
export function Result(props: { trial: Trial; owner?: string; onReplace: Replace }) {
  const t = props.trial;
  const r = t.result;
  const err = r?.error;
  const secrets = !!r?.warnings?.some((w) => w.kind === "secret");
  const ok = r && !t.failure ? r : null;
  const parts = ok && err?.kind !== "syntax" ? (ok.parts ?? []) : [];
  return (
    <div data-testid="try-result" aria-live="polite" className="flex min-h-0 min-w-0 flex-col gap-2 overflow-auto px-3 pt-2.5 pb-3 border-l border-border">
      {t.failure ? (
        <Note tone="err" flat className="rounded-md">
          <b className="font-semibold text-status-failed">Could not try the expression:</b> {t.failure}
        </Note>
      ) : !r ? (
        <p className="m-0 text-2xs text-muted-foreground">Evaluating …</p>
      ) : err ? (
        <ResultError trial={t} result={r} onReplace={props.onReplace} />
      ) : (
        <ResultValue result={r} link={t.field?.link !== undefined} secrets={secrets} />
      )}
      <DataNotes trial={t} result={r} secrets={secrets} />
      {parts.length > 0 && (
        <>
          <SectionHead title="Parts" right={err ? "evaluated as far as possible" : "values in this context"} />
          <div data-testid="try-parts" className="grid grid-cols-[minmax(0,1fr)_fit-content(35%)_60px] gap-x-3 gap-y-px font-mono text-2xs">
            {parts.map((p, i) => (
              <PartRow key={i} part={p} />
            ))}
          </div>
        </>
      )}
      <RunNotes trial={t} result={r} owner={props.owner} />
    </div>
  );
}
