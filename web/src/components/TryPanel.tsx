import { useContext, useEffect, useEffectEvent, useMemo, useRef, useState, type ReactNode } from "react";
import { defaultKeymap, history, historyKeymap } from "@codemirror/commands";
import { javascript } from "@codemirror/lang-javascript";
import { syntaxHighlighting } from "@codemirror/language";
import { EditorState, StateEffect, StateField } from "@codemirror/state";
import { Decoration, EditorView, keymap, lineNumbers, type DecorationSet } from "@codemirror/view";
import { classHighlighter } from "@lezer/highlight";
import type { Located } from "../expressions";
import { APIError } from "../files";
import { typeOf, type Truncation } from "../stepdata";
import {
  ancestors,
  hasForEach,
  loadOwn,
  loadTryOpen,
  offsetAt,
  ownDefaults,
  ownNames,
  saveOwn,
  saveTryOpen,
  toOriginal,
  tryExpression,
  TryContext,
  unclosed,
  usedPaths,
  valueAt,
  wordAt,
  type TryField,
  type TryRequest,
  type TryResult,
  type TrySource,
} from "../tryit";
import { Tree } from "./datapanel/Tree";
import { Stepper } from "./datapanel/ui";
import { Result } from "./tryit/Result";
import { ghostButton, label, segment, textButton } from "./tryit/styles";
import { lineOfError } from "./tryit/text";
import { mono } from "./tryit/ui";
import { ago } from "./SecretField";
import { BracesIcon, ChevronIcon, PlayIcon, ReloadIcon } from "./Icons";
import { ColumnSplit } from "./Splitter";

type Source = "run" | "own";

/** The state of "Try it" in the expression editor (mockup E25): test data, the result and where it fails. */
export interface Trial {
  src: TrySource;
  field?: TryField;
  open: boolean;
  toggle: () => void;
  /** Last run can be used: a field of an action or link in a workflow. */
  runnable: boolean;
  runId: string | null;
  source: Source;
  setSource: (s: Source) => void;
  entry: number;
  entries: number;
  setEntry: (n: number) => void;
  /** The context of the field in the last run (tree of the test data); missing: the server keeps no data for it. */
  context: { data?: Record<string, unknown>; missing?: string } | null;
  ownText: string;
  ownError: string | null;
  setOwnText: (t: string) => void;
  resetOwn: () => void;
  /** Copies the data of the last run into own data. */
  editAsOwn: () => void;
  result: TryResult | null;
  failure: string | null;
  /** The marks of an error in the expression, and in the text after ${…} when it is there. */
  marks: Located[];
  afterMark: [number, number] | null;
  /** For a call that is not closed: the sentence that says where. */
  hint: string | null;
  used: Set<string>;
  /** Cut test data the expression reads. */
  cutUsed: string[];
}

/** Loads and evaluates the test data of "Try it" while the expression is typed (250 ms after a pause). */
export function useTrial(field: TryField | undefined, fieldKey: string, text: string): Trial | null {
  const src = useContext(TryContext);
  const [open, setOpen] = useState(loadTryOpen);
  const runnable = !!src && src.kind === "workflow" && !!field && (field.action !== undefined || field.link !== undefined);
  const runId = runnable && src?.run && src.run.status !== "running" && src.steps ? src.run.id : null;
  const [source, setSource] = useState<Source>(runnable ? "run" : "own");
  const entries = src && hasForEach(src, field) ? (src.steps?.find((s) => s.actionId === field?.action)?.entries ?? 0) : 0;
  const [entry, setEntry] = useState(1);

  const ownId = `${field?.action ?? ""}|${field?.link ?? ""}|${fieldKey}`;
  // The field by its values: the caller passes a new object on each render.
  const [hasField, fieldAction, fieldLink, fieldName] = [!!field, field?.action, field?.link, field?.key ?? ""];
  const tried = useMemo<TryField | undefined>(
    () => (hasField ? { action: fieldAction, link: fieldLink, key: fieldName } : undefined),
    [hasField, fieldAction, fieldLink, fieldName],
  );
  const defaults = useMemo(() => (src ? JSON.stringify(ownDefaults(src, tried), null, 2) : "{}"), [src, tried]);
  const [ownText, setOwn] = useState(() => (src && loadOwn(src.path, ownId)) ?? defaults);
  const parsed = useMemo(() => {
    try {
      const v: unknown = JSON.parse(ownText);
      if (!v || typeof v !== "object" || Array.isArray(v)) return { error: "own data must be an object with names such as params" };
      const unknown = Object.keys(v).find((k) => src && !ownNames(src, tried).includes(k));
      if (unknown) return { error: `unknown name ${unknown} (expected ${src ? ownNames(src, tried).join(", ") : ""})` };
      return { data: v as Record<string, unknown> };
    } catch (e) {
      return { error: e instanceof Error ? e.message : String(e) };
    }
  }, [ownText, src, tried]);
  // The result stays at the last valid data.
  const lastValid = useRef<Record<string, unknown>>({});
  if (parsed.data) lastValid.current = parsed.data;
  const ownData = parsed.data ?? lastValid.current;
  const setOwnText = (t: string) => {
    setOwn(t);
    if (src) saveOwn(src.path, ownId, t === defaults ? null : t);
  };

  const ctxKey = runId ? `${runId}|${entry}` : "";
  const [context, setContext] = useState<{ key: string; data?: Record<string, unknown>; missing?: string } | null>(null);
  const contextRef = useRef(context);
  contextRef.current = context;
  const [result, setResult] = useState<TryResult | null>(null);
  const [failure, setFailure] = useState<string | null>(null);
  const [retry, setRetry] = useState(0);
  const evaluated = useRef(false);

  // Reads the values of the latest render when the effect below sends a request.
  const request = useEffectEvent((run: boolean, includeContext: boolean): TryRequest | null => {
    if (!src) return null;
    if (run) {
      if (!runId || !field) return null;
      return {
        expression: text,
        file: { path: src.path },
        field: field.link !== undefined ? { link: field.link } : { action: field.action, key: field.key },
        context: { source: "run", runId, entry: entries ? entry : undefined },
        includeContext: includeContext || undefined,
      };
    }
    return {
      expression: text,
      file: { path: src.path },
      field: { action: field?.action, link: field?.link, key: field?.key, forEach: hasForEach(src, field) || undefined },
      environment: src.environment || undefined,
      context: { source: "data", data: ownData },
    };
  });

  useEffect(() => {
    if (!src || !open) return;
    const run = source === "run";
    const known = contextRef.current?.key === ctxKey ? contextRef.current : null;
    if (run && known?.missing) return;
    const req = request(run, run && !known);
    if (!req) return;
    const ctl = new AbortController();
    // A new input cancels the request still running; the first one goes at once.
    const timer = setTimeout(
      () => {
        tryExpression(req, ctl.signal).then(
          (res) => {
            evaluated.current = true;
            if (req.includeContext) setContext({ key: ctxKey, data: res.context ?? {} });
            setResult(res);
            setFailure(null);
          },
          (e: unknown) => {
            if (ctl.signal.aborted) return;
            if (e instanceof APIError && e.status === 429) {
              // Other expressions are being evaluated: try again shortly, the last result stays.
              setTimeout(() => !ctl.signal.aborted && setRetry((r) => r + 1), 300);
              return;
            }
            if (run && e instanceof APIError && e.status === 404) {
              setContext({ key: ctxKey, missing: e.message });
              return;
            }
            setFailure(e instanceof Error ? e.message : String(e));
          },
        );
      },
      evaluated.current && !req.includeContext ? 250 : 0,
    );
    return () => {
      clearTimeout(timer);
      ctl.abort();
    };
    // A new request for each of these; request() reads them.
  }, [src, open, source, ctxKey, text, ownData, retry, field?.action, field?.link, field?.key]);

  // With own data the context of the last run still loads, for "From last run" (#802): the
  // request of "Last run" ends when the source changes before its answer is there.
  useEffect(() => {
    if (!src || !open || source !== "own" || !runId || contextRef.current?.key === ctxKey) return;
    const req = request(true, true);
    if (!req) return;
    const ctl = new AbortController();
    tryExpression(req, ctl.signal).then(
      (res) => setContext({ key: ctxKey, data: res.context ?? {} }),
      (e: unknown) => {
        if (ctl.signal.aborted) return;
        if (e instanceof APIError && e.status === 429) setTimeout(() => !ctl.signal.aborted && setRetry((r) => r + 1), 300);
        else if (e instanceof APIError && e.status === 404) setContext({ key: ctxKey, missing: e.message });
      },
    );
    return () => ctl.abort();
  }, [src, open, source, runId, ctxKey, retry]);

  const shownContext = context?.key === ctxKey ? context : null;
  const testData = source === "run" ? shownContext?.data : ownData;
  const after = result?.afterVariables ?? text;
  const used = useMemo(() => {
    const out = usedPaths(after, testData);
    // Variables ${NAME} are read from vars (not secrets or environment variables).
    const vars = testData?.vars as Record<string, unknown> | undefined;
    for (const m of text.matchAll(/(?<!\$)\$\{([A-Za-z_][\w.-]*)(?::-[^}]*)?\}/g)) if (vars && m[1] in vars) out.add(`vars.${m[1]}`);
    return out;
  }, [after, text, testData]);
  const cutUsed = useMemo(
    () =>
      source === "run"
        ? (result?.warnings ?? []).filter((w) => w.kind === "truncated" && w.path && [...used].some((u) => u === w.path || u.startsWith(w.path + ".") || u.startsWith(w.path + "["))).map((w) => w.path!)
        : [],
    [result, used, source],
  );

  // Where the expression fails: positions are those in the text after ${…} (E25a), marked in
  // the expression where they map to it, else in the line "After variables".
  const located = useMemo(() => {
    const err = result?.error;
    if (!err) return { marks: [] as Located[], afterMark: null, hint: null };
    const at = offsetAt(after, err.line, err.column);
    const orig = result?.afterVariables ? toOriginal(text, after, at) : at;
    if (orig === null) return { marks: [], afterMark: wordAt(after, at), hint: null };
    const [from, to] = wordAt(text, orig);
    const marks: Located[] = [{ from, to, message: err.message, fix: err.suggestion }];
    let hint: string | null = null;
    const br = err.kind === "syntax" ? unclosed(text, orig) : null;
    if (br !== null) {
      const name = /[A-Za-z_]\w*$/.exec(text.slice(0, br))?.[0] ?? "";
      const end = text.indexOf("}}", br);
      marks[0] = { from: end < 0 ? from : end, to: end < 0 ? to : end + 2, message: err.message };
      marks.push({ from: br - name.length, to: br + 1, message: `${name}( is not closed`, bracket: true });
      const col = br - name.length - text.lastIndexOf("\n", br - name.length - 1);
      hint = `missing ) – ${name}( at column ${col} is not closed. Add ) before }}.`;
    }
    return { marks, afterMark: null, hint };
  }, [result, text, after]);

  if (!src) return null;
  return {
    src,
    field,
    open,
    toggle: () => {
      saveTryOpen(!open);
      setOpen(!open);
    },
    runnable,
    runId,
    source,
    setSource,
    entry,
    entries,
    setEntry,
    context: shownContext,
    ownText,
    ownError: parsed.error ?? null,
    setOwnText,
    resetOwn: () => setOwnText(defaults),
    editAsOwn: () => {
      const data = shownContext?.data;
      if (!data) return;
      const names = ownNames(src, field).filter((n) => n !== "env" && n !== "request" && data[n] !== undefined && data[n] !== null);
      setOwnText(JSON.stringify(Object.fromEntries(names.map((n) => [n, data[n]])), null, 2));
      setSource("own");
    },
    result,
    failure,
    ...located,
    used,
    cutUsed,
  };
}

/** Footer text of the expression editor while "Try it" shows a result. */
export function trialStatus(t: Trial | null): ReactNode {
  if (!t?.open || !t.result || (t.source === "run" && !t.runId)) return null;
  const parts: ReactNode[] = [];
  if (t.result.error) {
    parts.push(
      <span key="e">
        <span className="text-destructive">✖</span> {t.result.error.kind === "syntax" ? "Cannot be read" : t.source === "run" ? "Fails with the data of the last run" : "Fails with own data"}
      </span>,
    );
  }
  if (t.cutUsed.length > 0) {
    parts.push(
      <span key="c">
        <span className="text-warning">⚠</span> test data cut
      </span>,
    );
  }
  return parts.length === 0 ? null : parts.flatMap((p, i) => (i === 0 ? [p] : [" · ", p]));
}

/**
 * "Try it" below the expression (mockup design/mockups/e25-expressions.html): test data of the
 * last run or own data on the left, the result with its type, the parts and errors on the right.
 */
export function TryPanel(props: { trial: Trial; owner?: string; onReplace: (from: number, to: number, text: string) => void; onInsert: (path: string) => void }) {
  const t = props.trial;
  const run = t.src.run;
  const empty = t.source === "run" && (!t.runId || !!t.context?.missing);
  return (
    <div data-testid="try" className={"flex flex-col overflow-hidden rounded-lg border border-border bg-background " + (t.open ? "min-h-0 flex-1" : "shrink-0")}>
      <div className={"flex h-10.5 shrink-0 items-center gap-2.5 bg-muted pr-2 pl-3 whitespace-nowrap" + (t.open ? " border-b border-border" : "")}>
        <button type="button" aria-expanded={t.open} onClick={t.toggle} className="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-xs font-semibold text-foreground">
          <ChevronIcon open={t.open} width={12} height={12} className="text-muted-foreground" />
          Try it
        </button>
        {!t.open && <span className="text-2xs text-muted-foreground">Evaluate the expression with test data</span>}
        {t.open && (
          <>
            <div role="group" aria-label="Test data" className="inline-flex gap-0.5 rounded-md border border-border bg-muted p-0.5">
              <button
                type="button"
                className={segment}
                aria-pressed={t.source === "run"}
                disabled={!t.runnable}
                title={t.runnable ? "The data this field had in the last run started in the editor" : t.src.kind === "pipeline" ? "Only in workflows; runs of pipelines keep no data" : "Only for fields of actions and links"}
                onClick={() => t.setSource("run")}
              >
                Last run
              </button>
              <button type="button" className={segment} aria-pressed={false} disabled title={t.src.kind === "pipeline" ? "Records of the data preview are not offered yet; use own data" : "Only for pipelines"}>
                Preview
              </button>
              <button type="button" className={segment} aria-pressed={t.source === "own"} onClick={() => t.setSource("own")}>
                Own data
              </button>
            </div>
            {t.source === "run" && run && t.runId ? (
              <span data-testid="try-run" className="inline-flex items-center gap-1.5 overflow-hidden text-2xs text-ellipsis text-muted-foreground">
                <PlayIcon width={10} height={10} />
                Run {mono(run.id.slice(0, 12))}
                {[run.environment, ago(new Date(run.started).toISOString())].filter(Boolean).map((x) => (
                  <span key={x}>
                    <span className="text-border">|</span> {x}
                  </span>
                ))}
              </span>
            ) : t.source === "own" ? (
              <span className="text-2xs text-muted-foreground">Not saved · this browser tab only</span>
            ) : null}
            <span className="flex-1" />
            {!empty && (
              <span className="inline-flex items-center gap-1.25 text-2xs text-muted-foreground" title="Evaluated by the server while you type">
                <span className="size-1.5 rounded-full bg-status-running" />
                Live
              </span>
            )}
          </>
        )}
      </div>
      {t.open &&
        (empty ? (
          <EmptyTry trial={t} owner={props.owner} />
        ) : (
          <ColumnSplit storageKey="runnel.layout.trySplit" defaultWidth={380} className="min-h-0 flex-1">
            {t.source === "run" ? <RunData trial={t} owner={props.owner} onInsert={props.onInsert} /> : <OwnData trial={t} />}
            <Result trial={t} owner={props.owner} onReplace={props.onReplace} />
          </ColumnSplit>
        ))}
    </div>
  );
}

function EmptyTry(props: { trial: Trial; owner?: string }) {
  const t = props.trial;
  const running = t.src.run?.status === "running";
  return (
    <div data-testid="try-empty" className="grid min-h-0 flex-1 place-items-center p-4">
      <div className="max-w-120 text-center text-xs text-muted-foreground">
        <span className="inline-grid size-9 place-items-center rounded-full bg-muted">
          <BracesIcon width={18} height={18} />
        </span>
        <h3 className="mt-2 mb-1 text-sm font-semibold text-foreground">{running ? "The run has not ended yet" : t.context?.missing ? "No data of this step in the last run" : "No data of a run yet"}</h3>
        {running ? (
          <div>Its data shows here when it has ended.</div>
        ) : (
          <>
            <div>
              {t.context?.missing && <>The server says: {t.context.missing}. </>}
              Run the workflow to use its data: the result then shows what {props.owner ? mono(props.owner) : "the field"} would get. Only the last run started in the editor keeps data; runs from the history, triggers and{" "}
              {mono("runnel run")} do not.
            </div>
            <div className="mt-3 flex justify-center gap-2">
              <button type="button" onClick={t.src.onRun} className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-primary bg-primary px-2.5 text-xs font-medium text-primary-foreground">
                <PlayIcon width={12} height={12} />
                Run <kbd className="font-mono text-[10px] opacity-75">F5</kbd>
              </button>
              <button type="button" onClick={() => t.setSource("own")} className="inline-flex h-7 cursor-pointer items-center rounded-md border border-input bg-background px-2.5 text-xs font-medium text-foreground hover:bg-muted">
                Use own data
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  );
}

function PaneHead(props: { title: string; children?: ReactNode; right?: ReactNode }) {
  return (
    <div className="flex h-8 shrink-0 items-center gap-2 border-b border-border pr-2 pl-3 whitespace-nowrap">
      <span className={label}>{props.title}</span>
      <span className="truncate text-2xs text-muted-foreground">{props.children}</span>
      <span className="flex-1" />
      {props.right}
    </div>
  );
}

function Legend(props: { right: ReactNode }) {
  return (
    <div className="flex shrink-0 items-center gap-1.5 border-t border-border px-3 py-1.5 text-2xs text-muted-foreground">
      <span className="h-3 w-0.5 rounded-sm bg-expression" />
      Used by the expression
      <span className="flex-1" />
      {props.right}
    </div>
  );
}

const roots = ["params", "vars", "env", "run", "results", "result", "row", "request"];

function RunData(props: { trial: Trial; owner?: string; onInsert: (path: string) => void }) {
  const t = props.trial;
  const data = t.context?.data;
  // The names in a fixed order, without those that are always empty when trying (env, request).
  const shown = useMemo(() => {
    if (!data) return null;
    const keys = roots.filter((k) => k in data && !(k === "request" && data[k] === null) && !(k === "env" && Object.keys((data[k] as object) ?? {}).length === 0));
    return Object.fromEntries(keys.map((k) => [k, data[k]]));
  }, [data]);
  const cuts = useMemo<Truncation[]>(
    () =>
      (t.result?.warnings ?? []).flatMap((w) => {
        const m = /\((\d+) of (\d+) kept\)/.exec(w.message);
        if (w.kind !== "truncated" || !w.path || !m || !data) return [];
        const ty = typeOf(valueAt(data, w.path));
        return [{ part: "output", path: w.path, kind: ty === "list" ? "list" : ty === "object" ? "object" : "text", kept: Number(m[1]), length: Number(m[2]) }];
      }),
    [t.result, data],
  );
  const open = useMemo(() => ["params", "run", "results", "result", "row", ...ancestors(t.used)], [t.used]);
  const link = t.field?.link !== undefined;
  return (
    <div className="flex min-h-0 min-w-0 flex-col">
      <PaneHead title="Test data" right={t.entries > 0 && <Stepper what="Entry" n={t.entry} of={t.entries} onChoose={t.setEntry} />}>
        {link ? (
          <>Data at the link {mono(props.owner)} · result of its source</>
        ) : (
          <>Data before {mono(t.field?.action)} · steps that ran before it</>
        )}
      </PaneHead>
      <div className="min-h-0 flex-1 overflow-auto py-0.5" data-testid="try-data">
        {shown ? (
          <Tree key={`${t.runId}|${t.entry}`} value={shown} cuts={cuts} selected={null} base="" onSelect={() => undefined} open={open} label="Test data" used={t.used} cutSign onInsert={props.onInsert} />
        ) : (
          <p className="m-3 text-2xs text-muted-foreground">Loading the data of the run…</p>
        )}
      </div>
      <Legend
        right={
          <button type="button" className={textButton} disabled={!shown} onClick={t.editAsOwn}>
            Edit as own data
          </button>
        }
      />
    </div>
  );
}

function OwnData(props: { trial: Trial }) {
  const t = props.trial;
  return (
    <div className="flex min-h-0 min-w-0 flex-col">
      <PaneHead
        title="Own data"
        right={
          <>
            <button type="button" className={ghostButton} title="Fill from the parameters with their defaults and the fields the expression can use" onClick={t.resetOwn}>
              <ReloadIcon width={12} height={12} />
              Reset
            </button>
            {t.runnable && (
              <button type="button" className={ghostButton} disabled={!t.context?.data} title={t.context?.data ? "Copy the data of the last run" : "No data of a run yet"} onClick={t.editAsOwn}>
                From last run
              </button>
            )}
          </>
        }
      >
        JSON
      </PaneHead>
      <JsonInput value={t.ownText} invalid={t.ownError !== null} onChange={t.setOwnText} />
      <div data-testid="try-own-status" className="shrink-0 border-t border-border px-3 py-1.5 text-2xs text-muted-foreground">
        {t.ownError !== null ? (
          <>
            <span className="text-destructive">✖</span> Invalid JSON: {t.ownError}. The result is that of the last valid data.
          </>
        ) : (
          <>Filled from the parameters with their defaults and the names of this field. Kept in this browser tab only; the server evaluates with it and keeps nothing.</>
        )}
      </div>
    </div>
  );
}

// ---------- JSON field of own data ----------

const setErrorLine = StateEffect.define<number | null>();
const errorLine = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(deco, tr) {
    for (const e of tr.effects) {
      if (e.is(setErrorLine)) {
        if (e.value === null || e.value > tr.state.doc.lines) return Decoration.none;
        return Decoration.set([Decoration.line({ class: "rs-error-line" }).range(tr.state.doc.line(e.value).from)]);
      }
    }
    return deco.map(tr.changes);
  },
  provide: (f) => EditorView.decorations.from(f),
});

/** Own data as JSON (CodeMirror like the other code fields); an invalid line is marked. */
function JsonInput(props: { value: string; invalid: boolean; onChange: (text: string) => void }) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const change = useRef(props.onChange);
  change.current = props.onChange;
  // The text when the editor is created; later values follow in the effect below.
  const initialText = useEffectEvent(() => props.value);
  useEffect(() => {
    const v = new EditorView({
      parent: host.current!,
      state: EditorState.create({
        doc: initialText(),
        extensions: [
          history(),
          lineNumbers(),
          javascript(),
          syntaxHighlighting(classHighlighter),
          keymap.of([...historyKeymap, ...defaultKeymap]),
          errorLine,
          EditorView.contentAttributes.of({ "aria-label": "Own data (JSON)", spellcheck: "false" }),
          EditorView.updateListener.of((u) => {
            if (u.docChanged) change.current(u.state.doc.toString());
          }),
        ],
      }),
    });
    view.current = v;
    return () => {
      v.destroy();
      view.current = null;
    };
  }, []);
  // Reset and "From last run" replace the text.
  useEffect(() => {
    const v = view.current;
    if (v && v.state.doc.toString() !== props.value) v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: props.value } });
    v?.dispatch({ effects: setErrorLine.of(props.invalid ? lineOfError(props.value) : null) });
  }, [props.value, props.invalid]);
  return <div ref={host} data-testid="try-own" data-invalid={props.invalid || undefined} className="runnel-script runnel-json min-h-0 flex-1" />;
}
