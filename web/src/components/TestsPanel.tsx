import { useEffect, useMemo, useState } from "react";
import { createFile, fetchFile, isTest, useProjectFiles } from "../files";
import { diffText, runTests, testTarget, testTemplate, useTestResults, type TestResult } from "../tests";
import { Dialog } from "./Dialog";
import { FlaskIcon, PipelineIcon, PlayIcon, PlusIcon, WorkflowIcon } from "./Icons";
import { StatusChip } from "./TestView";

type Target = { kind: "pipeline" | "workflow"; name: string };

const clock = (t: number) => new Date(t).toLocaleTimeString("en-GB");
const fileName = (p: string) => p.slice(p.lastIndexOf("/") + 1);

/** What each test file runs, read from the files (again each time the list changes). */
function useTargets(paths: string[]): Map<string, Target | null> {
  const [targets, setTargets] = useState(() => new Map<string, Target | null>());
  const key = paths.join("\n");
  useEffect(() => {
    let live = true;
    Promise.all(
      key
        .split("\n")
        .filter(Boolean)
        .map((p) =>
          fetchFile(p).then(
            (f) => [p, testTarget(f.text)] as const,
            () => [p, null] as const,
          ),
        ),
    ).then((list) => live && setTargets(new Map(list)));
    return () => {
      live = false;
    };
  }, [key]);
  return targets;
}

/** The first difference of a result in a line, the description of a test that passed. */
function firstLine(r: TestResult): { text: string; more: number; muted: boolean } {
  if (r.status === "error") return { text: r.error ?? r.problems?.[0]?.message ?? "The test did not run", more: 0, muted: false };
  if (r.status === "failed" && r.diffs.length > 0) return { text: diffText(r.diffs[0]), more: r.diffCount - 1, muted: false };
  if (r.status === "failed" && r.error) return { text: r.error, more: 0, muted: false };
  return { text: r.description ?? "", more: 0, muted: true };
}

/**
 * The tab "Tests" below the canvas of a pipeline or workflow (mockup E46a, state list): the
 * tests of the project or of the open file with their last result in this session; "Run all"
 * runs the shown ones one after the other.
 */
export function TestsPanel(props: { target: Target | null; onOpenFile: (path: string) => void; onReloadExplorer: () => void }) {
  const files = useProjectFiles();
  const all = useMemo(() => files.filter(isTest).sort(), [files]);
  const targets = useTargets(all);
  const { results, running } = useTestResults(all);
  const [only, setOnly] = useState(true);
  const [creating, setCreating] = useState(false);
  // A result names its target for sure; the file is read for the tests not run yet.
  const targetOf = (p: string) => results.get(p)?.target ?? targets.get(p) ?? null;
  const own = props.target ? all.filter((p) => targetOf(p)?.kind === props.target!.kind && targetOf(p)?.name === props.target!.name) : all;
  const shown = props.target && only ? own : all;
  const done = shown.map((p) => results.get(p)).filter((r): r is TestResult => !!r);
  const count = (s: TestResult["status"]) => done.filter((r) => r.status === s).length;
  const last = done.reduce((t, r) => Math.max(t, r.ranAt), 0);
  const summary = [count("passed") && `${count("passed")} passed`, count("failed") && `${count("failed")} failed`, count("error") && `${count("error")} with errors`]
    .filter(Boolean)
    .join(" · ");
  const what = props.target?.kind === "workflow" ? "This workflow" : "This pipeline";
  return (
    <div data-testid="tests-panel" className="flex min-h-0 flex-1 flex-col border-t border-border text-xs">
      <div className="flex h-9 flex-none items-center gap-2 border-b border-border px-3">
        <button
          type="button"
          disabled={shown.length === 0 || running.size > 0}
          onClick={() => void runTests(shown)}
          className="inline-flex h-6.5 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2 text-xs font-medium hover:bg-muted disabled:cursor-default disabled:opacity-50"
        >
          <span className="text-status-success">
            <PlayIcon width={12} height={12} />
          </span>
          Run all
        </button>
        {props.target && (
          <div role="group" aria-label="Which tests" className="inline-flex rounded-md border border-border bg-muted p-0.5">
            {[
              [true, `${what} · ${own.length}`],
              [false, `All · ${all.length}`],
            ].map(([value, label]) => (
              <button
                key={String(value)}
                type="button"
                aria-pressed={only === value}
                onClick={() => setOnly(value as boolean)}
                className="h-5.5 cursor-pointer rounded-sm border-0 bg-transparent px-2 text-xs text-muted-foreground aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-sm"
              >
                {label}
              </button>
            ))}
          </div>
        )}
        <span data-testid="tests-summary" className="text-muted-foreground">
          {running.size > 0 ? `Running ${running.size === 1 ? "1 test" : `${running.size} tests`}…` : summary ? `${summary} · ${clock(last)}` : ""}
        </span>
        <span className="flex-1" />
        {props.target && (
          <button
            type="button"
            onClick={() => setCreating(true)}
            className="inline-flex h-6.5 cursor-pointer items-center gap-1.5 rounded-md border-0 bg-transparent px-2 text-xs text-foreground hover:bg-muted"
          >
            <PlusIcon width={12} height={12} />
            New test…
          </button>
        )}
      </div>
      <div role="table" aria-label="Tests" className="min-h-0 flex-1 overflow-auto">
        <div role="row" className="grid h-6 grid-cols-[90px_minmax(160px,1fr)_minmax(140px,1fr)_56px_minmax(200px,2fr)] items-center gap-3 bg-muted px-3 text-2xs text-muted-foreground">
          <span role="columnheader">Result</span>
          <span role="columnheader">Test</span>
          <span role="columnheader">Runs</span>
          <span role="columnheader" className="text-right">
            Time
          </span>
          <span role="columnheader">First difference</span>
        </div>
        {shown.length === 0 && (
          <p className="m-0 px-3 py-2 text-muted-foreground">{props.target && only ? `No test runs this ${props.target.kind} yet.` : "The project has no tests."}</p>
        )}
        {shown.map((p) => {
          const r = results.get(p);
          const t = targetOf(p);
          const first = r ? firstLine(r) : null;
          return (
            <div
              key={p}
              role="row"
              data-testid="test-row"
              tabIndex={0}
              onClick={() => props.onOpenFile(p)}
              onKeyDown={(e) => e.key === "Enter" && props.onOpenFile(p)}
              className="grid h-7 cursor-pointer grid-cols-[90px_minmax(160px,1fr)_minmax(140px,1fr)_56px_minmax(200px,2fr)] items-center gap-3 border-b border-border px-3 hover:bg-muted/60"
            >
              <span role="cell">
                {running.has(p) ? (
                  <span className="inline-flex h-4.5 items-center gap-1.25 rounded-full bg-accent px-1.75 text-2xs font-semibold text-primary">
                    <i className="size-2.5 animate-spin rounded-full border-2 border-primary border-r-transparent motion-reduce:animate-none" />
                    Running
                  </span>
                ) : r ? (
                  <StatusChip status={r.status} small />
                ) : (
                  <span className="text-muted-foreground">– not run</span>
                )}
              </span>
              <span role="cell" className="flex min-w-0 items-center gap-1.5 font-mono" title={p}>
                <FlaskIcon width={13} height={13} className="shrink-0 text-muted-foreground" />
                <span className="truncate">{fileName(p)}</span>
              </span>
              <span role="cell" className="flex min-w-0 items-center gap-1.5 text-muted-foreground">
                {t && (t.kind === "workflow" ? <WorkflowIcon width={12} height={12} /> : <PipelineIcon width={12} height={12} />)}
                <span className="truncate">{t ? `${t.kind} ${t.name}` : ""}</span>
              </span>
              <span role="cell" className="text-right font-mono text-muted-foreground">
                {r && r.status !== "error" ? `${r.durationMs} ms` : ""}
              </span>
              <span role="cell" className="flex min-w-0 font-mono" title={first?.text}>
                <span className={"truncate " + (first?.muted ? "text-muted-foreground" : "")}>{first?.text}</span>
                {first && first.more > 0 && <span className="shrink-0 whitespace-pre text-muted-foreground"> · +{first.more} more</span>}
              </span>
            </div>
          );
        })}
      </div>
      {creating && props.target && (
        <NewTestDialog
          target={props.target}
          files={all}
          onCancel={() => setCreating(false)}
          onCreated={(p) => {
            setCreating(false);
            props.onReloadExplorer();
            props.onOpenFile(p);
          }}
        />
      )}
    </div>
  );
}

/** "New test…": a test file for the open pipeline or workflow, in the folder of the other tests. */
function NewTestDialog(props: { target: Target; files: string[]; onCancel: () => void; onCreated: (path: string) => void }) {
  const folder = useMemo(() => {
    const p = props.files[0];
    return p && p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "tests";
  }, [props.files]);
  const [name, setName] = useState(() => {
    for (let i = 1; ; i++) {
      const n = i === 1 ? props.target.name : `${props.target.name}-${i}`;
      if (!props.files.some((f) => fileName(f) === `${n}.test.yaml`)) return n;
    }
  });
  const [error, setError] = useState<string | null>(null);
  const path = `${folder}/${name}.test.yaml`;
  const invalid = !/^[A-Za-z0-9][A-Za-z0-9_-]*$/.test(name) ? "Use letters, digits, - and _." : props.files.includes(path) ? "A test with this name exists." : null;
  const create = () => {
    if (invalid) return;
    createFile(path, testTemplate(props.target.kind, props.target.name)).then(
      () => props.onCreated(path),
      (err: unknown) => setError(err instanceof Error ? err.message : String(err)),
    );
  };
  return (
    <Dialog
      title="New test"
      form
      icon={<FlaskIcon width={15} height={15} />}
      iconClass="bg-accent text-primary"
      onCancel={props.onCancel}
      actions={[
        { label: "Cancel", onClick: props.onCancel },
        { label: "Create", tone: "primary", onClick: create, disabled: !!invalid },
      ]}
    >
      <p>
        A test of the {props.target.kind} <b className="font-mono">{props.target.name}</b>.
      </p>
      <label className="flex items-center gap-1 font-mono text-xs text-foreground">
        <span className="text-muted-foreground">{folder}/</span>
        <input
          aria-label="Name of the new test"
          value={name}
          onChange={(e) => {
            setName(e.target.value);
            setError(null);
          }}
          onKeyDown={(e) => e.key === "Enter" && create()}
          className="h-7 min-w-0 flex-1 rounded-md border border-input bg-background px-2 font-mono text-xs"
        />
        <span className="text-muted-foreground">.test.yaml</span>
      </label>
      {(invalid || error) && <p className="mt-1.5 text-2xs text-destructive">✖ {error ?? invalid}</p>}
    </Dialog>
  );
}
