import { useEffect, useMemo, useState } from "react";
import { createFile, fetchFile, isTest, useProjectFiles } from "../files";
import { diffText, runTests, testTarget, testTemplate, useTestResults, type TestResult } from "../tests";
import { Dialog } from "./Dialog";
import { FlaskIcon, PipelineIcon, PlayIcon, PlusIcon, WorkflowIcon } from "./Icons";
import { StatusChip } from "./TestView";
import { Button } from "./ui/Button";
import { Empty } from "./ui/Empty";
import { TextField } from "./ui/fields";
import { HeadRow, num, Row } from "./ui/table";
import { rowTip } from "./ui/Tooltip";
import { Views } from "./ui/Views";

const columns = "grid-cols-[90px_minmax(160px,1.5fr)_minmax(140px,1fr)_56px_minmax(200px,2fr)] gap-3 px-3";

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
      <div className="flex h-10 flex-none items-center gap-2 border-b border-border px-3">
        <Button icon={<PlayIcon width={12} height={12} className="text-status-success" />} disabled={shown.length === 0 || running.size > 0} onClick={() => void runTests(shown)}>
          Run all
        </Button>
        {props.target && (
          <Views
            label="Which tests"
            value={only ? "own" : "all"}
            options={[
              { value: "own", label: `${what} · ${own.length}` },
              { value: "all", label: `All · ${all.length}` },
            ]}
            onChange={(v) => setOnly(v === "own")}
          />
        )}
        <span data-testid="tests-summary" className="text-muted-foreground">
          {running.size > 0 ? `Running ${running.size === 1 ? "1 test" : `${running.size} tests`}…` : summary ? `${summary} · ${clock(last)}` : ""}
        </span>
        <span className="flex-1" />
        {props.target && (
          <Button kind="ghost" icon={<PlusIcon width={12} height={12} />} onClick={() => setCreating(true)}>
            New test…
          </Button>
        )}
      </div>
      <div className="flex min-h-0 flex-1 flex-col overflow-auto">
        <div role="table" aria-label="Tests">
          <HeadRow columns={columns} heads={["Result", "Test", "Runs", { label: "Time", num: true }, "First difference"]} />
        {shown.map((p) => {
          const r = results.get(p);
          const t = targetOf(p);
          const first = r ? firstLine(r) : null;
          return (
            <Row key={p} data-testid="test-row" columns={columns} onOpen={() => props.onOpenFile(p)}>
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
              <span role="cell" className="flex min-w-0 items-center gap-1.5 font-mono" {...rowTip(p)}>
                <FlaskIcon width={13} height={13} className="shrink-0 text-muted-foreground" />
                <span className="truncate">{fileName(p)}</span>
              </span>
              <span role="cell" className="flex min-w-0 items-center gap-1.5 text-muted-foreground">
                {t && (t.kind === "workflow" ? <WorkflowIcon width={12} height={12} /> : <PipelineIcon width={12} height={12} />)}
                <span className="truncate">{t ? `${t.kind} ${t.name}` : ""}</span>
              </span>
              <span role="cell" className={num + " text-muted-foreground"}>
                {r && r.status !== "error" ? `${r.durationMs} ms` : ""}
              </span>
              <span role="cell" className="flex min-w-0 font-mono" {...rowTip(first?.text)}>
                <span className={"truncate " + (first?.muted ? "text-muted-foreground" : "")}>{first?.text}</span>
                {first && first.more > 0 && <span className="shrink-0 whitespace-pre text-muted-foreground"> · +{first.more} more</span>}
              </span>
            </Row>
          );
        })}
        </div>
        {shown.length === 0 && <Empty title={props.target && only ? `No test runs this ${props.target.kind} yet` : "The project has no tests"} />}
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
        <TextField
          code
          aria-label="Name of the new test"
          value={name}
          onChange={(e) => {
            setName(e.target.value);
            setError(null);
          }}
          onKeyDown={(e) => e.key === "Enter" && create()}
        />
        <span className="text-muted-foreground">.test.yaml</span>
      </label>
      {(invalid || error) && <p className="mt-1.5 text-2xs text-status-failed">✖ {error ?? invalid}</p>}
    </Dialog>
  );
}
