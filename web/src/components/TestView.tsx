import { useEffect, useState, type ReactNode } from "react";
import { tileColor, useCatalog } from "../catalog";
import { fieldType, statusLook, valueText, type TestDiff, type TestRecords, type TestResult, type TestRow, type TestSetup } from "../tests";
import { graphOf, validate, type Problem, type Workflow } from "../workflow";
import { CodeView } from "./CodeView";
import { ActionIcon, CheckIcon, CodeIcon, FlaskIcon, LinesIcon, PipelineIcon, PlayIcon, WorkflowIcon } from "./Icons";
import { TestPath, type PathStep } from "./TestPath";

const plural = (n: number, one: string, more = one + "s") => `${n} ${n === 1 ? one : more}`;
const clock = (t: number | string) => new Date(t).toLocaleTimeString("en-GB");

/**
 * The view "Result" of a test file (mockup E46a): what the test runs and gives, the button
 * "Run test" and the outcome of its last run in this session: the records of a pipeline
 * test, status, outputs and path of a workflow test, or why the test could not run.
 */
export function TestView(props: {
  path: string;
  text: string;
  result: TestResult | null;
  running: boolean;
  /** The line of the test file shown in the view of an error. */
  focusLine: number | null;
  onRun: () => void;
  /** "Accept actual…" (E46b3): only for a failed test. */
  onAccept: () => void;
  onOpenFile: (path: string) => void;
  onShowInYAML: (line: number) => void;
}) {
  const { result } = props;
  const graph = useTargetGraph(result?.target?.path);
  if (!result) {
    return (
      <div data-testid="test-result" className="flex flex-1 flex-col items-center justify-center gap-3 text-xs text-muted-foreground">
        <FlaskIcon width={28} height={28} />
        {props.running ? (
          <Running />
        ) : (
          <>
            <span>The test has not run in this session.</span>
            <button
              type="button"
              onClick={props.onRun}
              className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2.5 text-xs font-medium text-foreground hover:bg-muted"
            >
              <span className="text-status-success">
                <PlayIcon width={13} height={13} />
              </span>
              Run test
            </button>
          </>
        )}
      </div>
    );
  }
  const workflow = result.target?.kind === "workflow";
  return (
    <div data-testid="test-result" data-status={result.status} className="min-h-0 flex-1 overflow-auto bg-background">
      <div className="max-w-260 px-7 pt-4.5 pb-10 text-xs">
        <Summary result={result} running={props.running} onOpenFile={props.onOpenFile} onAccept={props.onAccept} />
        {result.status === "error" || (result.error && !result.records && !result.runStatus) ? (
          <ErrorBox result={result} path={props.path} text={props.text} focusLine={props.focusLine} onOpenFile={props.onOpenFile} onShowInYAML={props.onShowInYAML} />
        ) : (
          <>
            {result.error && <RunError text={result.error} />}
            {result.records?.map((r) => (
              <RecordsSection key={r.transform} records={r} type={graph?.actions?.find((a) => a.id === r.transform)?.type} />
            ))}
            {workflow && <WorkflowSections result={result} graph={graph} />}
          </>
        )}
        <Log result={result} open={workflow} />
      </div>
    </div>
  );
}

/** The target as a graph: the path of a workflow, the types of the transforms of a pipeline. */
function useTargetGraph(path: string | undefined): Workflow | undefined {
  const [graph, setGraph] = useState<{ path: string; graph: Workflow | undefined } | null>(null);
  useEffect(() => {
    if (!path) return;
    let live = true;
    validate(path).then(
      (v) => live && setGraph({ path, graph: graphOf(v) }),
      () => live && setGraph({ path, graph: undefined }),
    );
    return () => {
      live = false;
    };
  }, [path]);
  return graph && graph.path === path ? graph.graph : undefined;
}

function Running() {
  return (
    <span data-testid="test-running" className="inline-flex h-5.5 items-center gap-1.5 rounded-full bg-accent px-2.25 text-xs font-semibold text-primary">
      <i className="size-2.75 animate-spin rounded-full border-2 border-primary border-r-transparent motion-reduce:animate-none" />
      Running
    </span>
  );
}

export function StatusChip(props: { status: TestResult["status"]; small?: boolean }) {
  const look = statusLook[props.status];
  const tone = { success: "bg-success-soft text-success", danger: "bg-danger-soft text-destructive", warning: "bg-warning-soft text-warning" }[look.tone];
  return (
    <span data-testid="test-status" className={`inline-flex items-center gap-1.25 rounded-full font-semibold whitespace-nowrap ${tone} ${props.small ? "h-4.5 px-1.75 text-2xs" : "h-5.5 px-2.25 text-xs"}`}>
      {look.symbol} {look.label}
    </span>
  );
}

function Summary(props: { result: TestResult; running: boolean; onOpenFile: (path: string) => void; onAccept: () => void }) {
  const { result } = props;
  const target = result.target;
  const headline = result.status === "error" ? "The test did not run" : result.diffCount > 0 ? plural(result.diffCount, "difference") : "No differences";
  return (
    <div className="mb-4.5 flex items-start gap-4 rounded-lg border border-border bg-card px-4 py-3.5">
      <div className="min-w-0 flex-1">
        <h2 className="m-0 flex items-center gap-2.5 text-md font-semibold">
          <StatusChip status={result.status} />
          <span data-testid="test-headline">{headline}</span>
          <span className="text-2xs font-normal text-muted-foreground">
            {result.status === "error" ? clock(result.ranAt) : `ran ${clock(result.ranAt)} · ${result.durationMs} ms`}
          </span>
          {props.running && <Running />}
        </h2>
        {result.description && <p className="mt-0.5 mb-2 text-muted-foreground">{result.description}</p>}
        {target && (
          <dl className="m-0 grid grid-cols-[90px_1fr] gap-x-3 gap-y-0.75 text-2xs">
            <Fact label={target.kind === "workflow" ? "Workflow" : "Pipeline"}>
              {target.kind === "workflow" ? <WorkflowIcon width={13} height={13} /> : <PipelineIcon width={13} height={13} />}
              {target.path ? (
                <button type="button" onClick={() => props.onOpenFile(target.path!)} className="cursor-pointer border-0 bg-transparent p-0 font-mono text-[11px] text-primary underline">
                  {target.name}
                </button>
              ) : (
                <span className="font-mono text-[11px]">{target.name}</span>
              )}
              {target.path && <span className="text-muted-foreground">{target.path}</span>}
            </Fact>
            {result.setup && <SetupFacts setup={result.setup} compared={new Set(result.records?.map((r) => r.transform))} />}
          </dl>
        )}
      </div>
      <button
        type="button"
        onClick={props.onAccept}
        disabled={result.status !== "failed" || props.running}
        title={result.status === "failed" ? "Make the actual results the expected ones" : "Only a failed test has results to accept"}
        className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2.5 text-xs font-medium hover:bg-muted disabled:cursor-default disabled:opacity-50 disabled:hover:bg-background"
      >
        <CheckIcon width={13} height={13} />
        Accept actual…
      </button>
    </div>
  );
}

function Fact(props: { label: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-muted-foreground">{props.label}</dt>
      <dd className="m-0 flex flex-wrap items-center gap-1.5">{props.children}</dd>
    </>
  );
}

function SetupFacts(props: { setup: TestSetup; compared: Set<string> }) {
  const { setup } = props;
  const inputText = (i: NonNullable<TestSetup["inputs"]>[number]) =>
    i.path ? `reads ${i.path} with its own settings` : i.file ? `← ${plural(i.records ?? 0, "record")} from ${i.file}` : `← ${plural(i.records ?? 0, "record")} in this file`;
  return (
    <>
      {!!setup.inputs?.length && (
        <Fact label="Test data">
          {setup.inputs.map((i) => (
            <span key={i.id} className="inline-flex items-center gap-1.5">
              <b className="font-mono">{i.id}</b>
              <span className="text-muted-foreground">{inputText(i)}</span>
            </span>
          ))}
        </Fact>
      )}
      {!!setup.notRun?.length && (
        <Fact label="Not run">
          {setup.notRun.map((t) => (
            <span key={t.id} className="inline-flex items-center gap-1.5">
              <b className="font-mono">{t.id}</b>
              <span className="text-muted-foreground">
                {t.type} writes nothing in a test{props.compared.has(t.id) ? "; its records are compared" : ""}
              </span>
            </span>
          ))}
        </Fact>
      )}
      {!!setup.mocks?.length && (
        <Fact label="Mocks">
          {setup.mocks.map((m) => (
            <span key={m} className="inline-flex items-center gap-1.5">
              <b className="font-mono">{m}</b>
              <span className="inline-flex h-4 items-center rounded-sm border border-dashed border-primary bg-background px-1.25 text-[10px] font-semibold text-primary">mock</span>
            </span>
          ))}
          <span className="text-muted-foreground">{setup.mocks.length === 1 ? "does" : "do"} not run; the test gives the result</span>
        </Fact>
      )}
      {!!setup.allowExternal?.length && (
        <Fact label="Really run">
          <span className="font-mono">{setup.allowExternal.join(", ")}</span>
          <span className="text-muted-foreground">allowExternal: they reach outside</span>
        </Fact>
      )}
    </>
  );
}

function Section(props: { title: ReactNode; sum?: string; children: ReactNode; testId?: string }) {
  return (
    <section className="mb-4.5" data-testid={props.testId}>
      <h3 className="m-0 mb-2 flex items-center gap-2 text-sm font-semibold">
        {props.title}
        {props.sum && <span className="ml-auto text-2xs font-normal text-muted-foreground">{props.sum}</span>}
      </h3>
      {props.children}
    </section>
  );
}

const markLook: Record<TestRow["mark"], { symbol: string; title: string; color: string }> = {
  same: { symbol: "=", title: "Same", color: "text-success" },
  diff: { symbol: "≠", title: "A field differs", color: "text-destructive" },
  extra: { symbol: "+", title: "Not expected", color: "text-destructive" },
  missing: { symbol: "−", title: "Expected, did not come", color: "text-destructive" },
};

function RecordsSection(props: { records: TestRecords; type?: string }) {
  const { records } = props;
  const catalog = useCatalog("pipeline");
  const count = (m: TestRow["mark"]) => records.rows.filter((r) => r.mark === m).length;
  const sum = [`${records.expected} expected`, `${records.got} actual`];
  if (count("diff")) sum.push(`${count("diff")} differ${count("diff") === 1 ? "s" : ""}`);
  if (count("extra")) sum.push(`${count("extra")} not expected`);
  if (count("missing")) sum.push(`${count("missing")} missing`);
  const d = props.type ? catalog.get(props.type) : undefined;
  const cell = "border-t border-border px-2.5 py-1.5 align-top font-mono whitespace-nowrap";
  return (
    <Section
      testId={`records-${records.transform}`}
      title={
        <>
          <span className="grid size-5.5 place-items-center rounded-sm" style={{ background: d ? tileColor(d) : "var(--rn-kategorie-allgemein)", color: "var(--rn-tiefe-0)" }}>
            <ActionIcon type={props.type ?? ""} known={!!d} width={13} height={13} />
          </span>
          <span className="font-mono text-xs">{records.transform}</span>
          <span className="text-2xs font-normal text-muted-foreground">records that reach the transform · order: {records.order}</span>
        </>
      }
      sum={sum.join(" · ")}
    >
      <div className="overflow-x-auto rounded-md border border-border">
        <table className="w-full border-collapse text-2xs">
          <thead>
            <tr className="bg-muted text-left text-[10px] font-semibold text-muted-foreground">
              <th className="w-8.5 px-2.5 py-1.5" />
              <th className="px-2.5 py-1.5">Row</th>
              {records.fields.map((f) => (
                <th key={f} className="px-2.5 py-1.5 whitespace-nowrap">
                  {f}
                  <span className="ml-1 font-mono font-normal">{fieldType(records.rows, f)}</span>
                </th>
              ))}
              <th className="w-full" />
            </tr>
          </thead>
          <tbody>
            {records.rows.map((r, i) => {
              const look = markLook[r.mark];
              const values = r.got ?? r.expected ?? {};
              return (
                <tr key={i} data-mark={r.mark} className={r.mark === "extra" ? "bg-danger-soft/55" : undefined}>
                  <td className={`border-t border-border px-2.5 py-1.5 text-center font-bold ${look.color}`} title={look.title}>
                    {look.symbol}
                  </td>
                  <td className="border-t border-border px-2.5 py-1.5 text-muted-foreground">{i + 1}</td>
                  {records.fields.map((f) =>
                    r.fields?.includes(f) ? (
                      <td key={f} className={`${cell} bg-danger-soft`}>
                        <span className="mr-1.5 text-muted-foreground line-through">{valueText(r.expected?.[f])}</span>
                        <span className="font-semibold text-foreground">{valueText(r.got?.[f])}</span>
                      </td>
                    ) : (
                      <td key={f} className={r.mark === "missing" ? `${cell} text-muted-foreground line-through` : cell}>
                        {valueText(values[f])}
                      </td>
                    ),
                  )}
                  <td className="border-t border-border px-2.5 py-1.5 whitespace-nowrap text-muted-foreground">{rowNote(r)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {!!records.more && <p className="mt-1.5 mb-0 text-2xs text-muted-foreground">{plural(records.more, "more row")} not shown</p>}
      <div className="mt-1.5 flex flex-wrap gap-3.5 text-[10px] text-muted-foreground">
        <span>
          <b className="mr-0.75 text-success">=</b>same
        </span>
        <span>
          <b className="mr-0.75 text-destructive">≠</b>a field differs: <span className="line-through">expected</span> actual
        </span>
        <span>
          <b className="mr-0.75 text-destructive">+</b>not expected
        </span>
        <span>
          <b className="mr-0.75 text-destructive">−</b>expected, did not come
        </span>
      </div>
    </Section>
  );
}

function rowNote(r: TestRow): string {
  switch (r.mark) {
    case "extra":
      return "not expected";
    case "missing":
      return "expected, did not come";
    case "diff":
      return (r.fields ?? []).map((f) => (r.got && !(f in r.got) ? `${f}: missing` : `${f}: expected ${valueText(r.expected?.[f]) || "nothing"}, got ${valueText(r.got?.[f])}`)).join("; ");
  }
  return "";
}

function WorkflowSections(props: { result: TestResult; graph: Workflow | undefined }) {
  const { result, graph } = props;
  const expect = result.setup?.expect ?? {};
  const want = expect.status ?? "success";
  const outputs = Object.keys(expect.outputs ?? {});
  const differs = (kind: string, key: string) => result.diffs.find((d) => d.kind === kind && (d.field === key || d.step === key));
  const outputDiffs = outputs.filter((o) => differs("output", o)).length;
  const pathDiffs = result.diffs.filter((d) => d.kind === "not ran" || d.kind === "not skipped");
  const steps: Record<string, PathStep> = {};
  for (const a of graph?.actions ?? []) {
    const d = pathDiffs.find((x) => x.step === a.id);
    steps[a.id] = { status: result.steps?.[a.id], mock: !!result.setup?.mocks?.includes(a.id), failed: d && (d.kind === "not ran" ? "expected to run" : "expected to be skipped") };
  }
  // core.start always runs; it is not worth a note.
  const unnamed = (graph?.actions ?? [])
    .filter((a) => a.type !== "core.start")
    .map((a) => a.id)
    .filter((id) => result.steps?.[id] && !expect.ran?.includes(id) && !expect.skipped?.includes(id) && !steps[id].mock);
  const ok = result.runStatus === want;
  return (
    <>
      <Section title="Status" sum={`expected ${want}${expect.status ? "" : " (default)"}`} testId="test-run-status">
        {result.runStatus && (
          <span className={`inline-flex h-4.5 items-center gap-1 rounded-full px-1.75 text-2xs font-semibold ${result.runStatus === "success" ? "bg-success-soft text-success" : "bg-danger-soft text-destructive"}`}>
            {result.runStatus === "success" ? "✔ succeeded" : "✖ failed"}
          </span>
        )}
        <span className="ml-1.5 text-muted-foreground">{ok ? "as expected" : `expected ${want}`}</span>
      </Section>
      {outputs.length > 0 && (
        <Section title="Outputs" sum={`${outputs.length} compared · ${outputDiffs} differ${outputDiffs === 1 ? "s" : ""}`} testId="test-outputs">
          <table className="min-w-130 border-collapse border border-border text-2xs">
            <thead>
              <tr className="bg-muted text-left text-[10px] font-semibold text-muted-foreground">
                <th className="w-8.5 px-2.5 py-1.5" />
                <th className="px-2.5 py-1.5">Name</th>
                <th className="px-2.5 py-1.5">Expected</th>
                <th className="px-2.5 py-1.5">Actual</th>
              </tr>
            </thead>
            <tbody>
              {outputs.map((o) => {
                const d = differs("output", o);
                return (
                  <tr key={o} data-mark={d ? "diff" : "same"}>
                    <td className={`border-t border-border px-2.5 py-1.5 text-center font-bold ${d ? "text-destructive" : "text-success"}`} title={d ? "Differs" : "Same"}>
                      {d ? "≠" : "="}
                    </td>
                    <td className="border-t border-border px-2.5 py-1.5 font-mono">{o}</td>
                    <td className="border-t border-border px-2.5 py-1.5 font-mono">{valueText(expect.outputs?.[o])}</td>
                    <td className={`border-t border-border px-2.5 py-1.5 font-mono ${d ? "bg-danger-soft font-semibold" : ""}`}>{valueText(result.outputs?.[o])}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </Section>
      )}
      <Section
        title="Path"
        sum={`ran: ${expect.ran?.join(", ") || "–"} · skipped: ${expect.skipped?.join(", ") || "–"} · ${pathDiffs.length} differ${pathDiffs.length === 1 ? "s" : ""}`}
      >
        {graph ? <TestPath graph={graph} steps={steps} /> : <PathList diffs={pathDiffs} steps={result.steps} />}
        {unnamed.length > 0 && (
          <div className="mt-2 flex gap-2 rounded-sm bg-muted px-2.25 py-1.75 text-2xs text-muted-foreground">
            <span className="font-bold text-primary">i</span>
            <span>
              Steps the test does not name under <span className="font-mono">ran</span> or <span className="font-mono">skipped</span> (here{" "}
              <b className="font-mono">{unnamed.join(", ")}</b>) are shown, not compared.
            </span>
          </div>
        )}
      </Section>
    </>
  );
}

/** The path as text while the target cannot be shown as a graph. */
function PathList(props: { diffs: TestDiff[]; steps?: Record<string, string> }) {
  return (
    <ul className="m-0 list-none p-0 font-mono text-2xs">
      {Object.entries(props.steps ?? {}).map(([id, s]) => (
        <li key={id}>
          {id}: {s}
          {props.diffs.some((d) => d.step === id) && <span className="ml-1.5 text-destructive">✖ differs</span>}
        </li>
      ))}
    </ul>
  );
}

function RunError(props: { text: string }) {
  return (
    <div role="alert" className="mb-4.5 flex gap-2.5 rounded-md border border-destructive bg-danger-soft px-3.5 py-3 text-destructive">
      <span className="font-bold">✖</span>
      {props.text}
    </div>
  );
}

/** Why a test could not run, where in which file, and the test file with that line. */
function ErrorBox(props: {
  result: TestResult;
  path: string;
  text: string;
  focusLine: number | null;
  onOpenFile: (path: string) => void;
  onShowInYAML: (line: number) => void;
}) {
  const { result } = props;
  const problems: Problem[] = result.problems?.length ? result.problems : [];
  const first = problems.find((p) => p.severity === "error") ?? problems[0];
  const here = first?.file === props.path ? first : undefined;
  const where = (p: Problem) => `${p.file}${p.line ? `:${p.line}:${p.column ?? 1}` : ""}`;
  return (
    <>
      <div data-testid="test-error" className="flex gap-2.5 rounded-md border border-warning bg-warning-soft px-3.5 py-3">
        <span className="grid size-5 shrink-0 place-items-center rounded-full bg-warning text-xs font-bold text-tiefe-0">!</span>
        <div className="min-w-0">
          <b className="block text-xs">{first?.message ?? result.error}</b>
          {problems.length > 1 && <span>{plural(problems.length - 1, "more problem")} in files</span>}
          {first && <div className="font-mono text-[11px]">{where(first)}</div>}
          {first && (
            <div className="mt-2 flex items-center gap-2">
              {here?.line ? (
                <button
                  type="button"
                  onClick={() => props.onShowInYAML(here.line!)}
                  className="inline-flex h-6 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2 text-2xs font-medium hover:bg-muted"
                >
                  <CodeIcon width={12} height={12} />
                  Show in YAML
                </button>
              ) : (
                <button type="button" onClick={() => props.onOpenFile(first.file)} className="cursor-pointer border-0 bg-transparent p-0 text-2xs text-primary underline">
                  Open {first.file}
                </button>
              )}
            </div>
          )}
        </div>
      </div>
      <section className="mt-4.5 mb-4.5">
        <h3 className="m-0 mb-2 flex items-center gap-2 text-sm font-semibold">
          <CodeIcon width={14} height={14} />
          {props.path}
          <span className="ml-auto text-2xs font-normal text-muted-foreground">nothing was compared</span>
        </h3>
        <div className="flex max-h-80 rounded-md border border-border">
          <CodeView text={props.text} yaml focusLine={props.focusLine ?? here?.line ?? null} />
        </div>
      </section>
    </>
  );
}

function Log(props: { result: TestResult; open: boolean }) {
  const { log, logTruncated } = props.result;
  if (log.length === 0) return null;
  return (
    <details className="mt-1.5 rounded-md border border-border" open={props.open} data-testid="test-log">
      <summary className="flex h-7.5 cursor-pointer items-center gap-1.5 px-2.5 text-2xs font-semibold">
        <LinesIcon width={13} height={13} />
        Log of the run
        <span className="ml-auto font-normal text-muted-foreground">
          {plural(log.length, "line")}
          {logTruncated ? " (more not shown)" : ""}
        </span>
      </summary>
      {log.map((l, i) => (
        <div key={i} className="grid grid-cols-[92px_44px_1fr] gap-2 px-3 py-0.5 font-mono text-[11px] leading-normal whitespace-nowrap">
          <span className="text-muted-foreground">{new Date(l.time).toLocaleTimeString("en-GB") + "." + String(new Date(l.time).getMilliseconds()).padStart(3, "0")}</span>
          <span className={l.level === "error" ? "text-destructive" : l.level === "warn" ? "text-warning" : "text-primary"}>{l.level.toUpperCase()}</span>
          <span>{l.step ? `[${l.step}] ${l.msg}` : l.msg}</span>
        </div>
      ))}
    </details>
  );
}
