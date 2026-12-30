import { useMemo, useRef, useState, type KeyboardEvent } from "react";
import { keyHint, matches } from "../shortcuts";
import { completionStatus } from "@codemirror/autocomplete";
import type { EditorView } from "@codemirror/view";
import { place, recordAccess, tokens, type ExprContext, type Located } from "../expressions";
import type { TryField } from "../tryit";
import { ExpressionInput } from "./ExpressionInput";
import { LockIcon } from "./Icons";
import { TryPanel, trialStatus, useTrial } from "./TryPanel";
import { Modal } from "./Modal";
import { keepFocusInDialog } from "./returnFocus";
import { CloseButton } from "./CloseButton";
import { Button } from "./ui/Button";
import { SearchField } from "./ui/fields";
import { Kbd } from "./ui/Kbd";

/** An entry of the reference: what is shown and what a click inserts. */
interface RefEntry {
  name: string;
  type: string;
  description: string;
  /** Inserted text; an expression ({{ … }} added outside of one) or a variable ${…}. */
  insert: string;
}

/** The entries of the reference by group, in the order of the mockup. */
function reference(ctx: ExprContext): [string, RefEntry[]][] {
  const context: RefEntry[] = [];
  for (const f of ctx.record ?? []) {
    const access = recordAccess(f.name);
    context.push({ name: access, type: f.type ?? "field", description: "Field of the incoming record", insert: access });
  }
  for (const f of ctx.with ?? []) {
    context.push({ name: `with.${f.name}`, type: f.type ?? "string", description: f.description ?? "Field of the call", insert: `with.${f.name}` });
  }
  for (const v of ctx.values ?? []) {
    context.push({ name: `values.${v.name}`, type: v.type ?? "string", description: v.description ?? "Value set above", insert: `values.${v.name}` });
  }
  for (const p of ctx.params) {
    const parts = ["Parameter"];
    if (p.default) parts.push(`default ${p.default}`);
    if (p.required) parts.push("required");
    context.push({ name: `params.${p.name}`, type: p.type ?? "string", description: parts.join(" · "), insert: `params.${p.name}` });
  }
  for (const v of ctx.ref.variables) {
    context.push({ name: `vars.${v.name}`, type: "string", description: `Variable · ${v.value} · ${v.source}`, insert: `vars.${v.name}` });
  }
  for (const root of ctx.ref.roots) {
    if (root.name === "run") {
      for (const f of root.fields ?? []) context.push({ name: `run.${f.name}`, type: f.type, description: f.description, insert: `run.${f.name}` });
    } else if (root.name === "results") {
      for (const id of ctx.actions) {
        context.push({ name: `results.${id}`, type: "result", description: `Result of ${id}: success, status, output …`, insert: `results.${id}.` });
        // The values of core.set (S133b).
        for (const v of ctx.sets?.[id] ?? []) {
          const name = `results.${id}.output.${v.name}`;
          context.push({ name, type: v.type ?? "string", description: v.description ?? `Value of ${id}`, insert: name });
        }
        // Those of core.get-state with values (S166).
        for (const v of ctx.states?.[id] ?? []) {
          const name = `results.${id}.output.values.${v.name}`;
          context.push({ name, type: v.type ?? "string", description: `State read by ${id}`, insert: name });
        }
      }
    } else if (root.name === "result" || root.name === "env") {
      context.push({ name: root.name, type: root.type, description: root.description, insert: `${root.name}.` });
    }
  }
  const groups: [string, RefEntry[]][] = [["Context", context]];
  for (const f of ctx.ref.functions) {
    const group = f.group ?? "Functions";
    let entries = groups.find(([g]) => g === group)?.[1];
    if (!entries) {
      entries = [];
      groups.push([group, entries]);
    }
    entries.push({ name: f.signature ?? f.name, type: f.type, description: f.description, insert: `${f.name}(` });
  }
  return groups;
}

/** Whether a value is one expression and keeps the type of its result (ADR 0006). */
function keepsType(text: string): boolean {
  const t = text.trim();
  const exprs = tokens(t).filter((x) => x.kind === "expr");
  return exprs.length === 1 && exprs[0].from === 0 && exprs[0].to === t.length;
}

/**
 * The larger expression editor (roadmap S35b, mockup design/mockups/s35-expressions.html,
 * state "expanded"): line numbers and a searchable reference of names and functions;
 * a click on an entry inserts it at the cursor. Apply (Ctrl+Enter) writes the field,
 * Cancel and Escape leave it unchanged. Below the expression, "Try it" (E25b, mockup
 * design/mockups/e25-expressions.html) evaluates it with test data while typing.
 */
export function ExpressionDialog(props: {
  label: string;
  fieldKey: string;
  /** Id of the action or link the field belongs to, shown next to the field key. */
  owner?: string;
  /** The field for "Try it" with the data of the last run: of an action, or a link. */
  field?: TryField;
  value: string;
  multiline: boolean;
  /** Passed as written, e.g. SQL: only the text, without reference and "Try it" (its caller gives no TryContext). */
  literal?: boolean;
  problems: Located[];
  ctx: ExprContext;
  onApply: (value: string) => void;
  onCancel: () => void;
}) {
  const literal = props.literal ?? false;
  const [text, setText] = useState(props.value);
  const view = useRef<EditorView | null>(null);
  const textRef = useRef(text);
  textRef.current = text;
  const actions = useRef({ apply: props.onApply, cancel: props.onCancel });
  actions.current = { apply: props.onApply, cancel: props.onCancel };

  const trial = useTrial(props.field, props.fieldKey, text);
  const tryOpen = !!trial?.open;

  /** Inserts a name, function or path at the cursor, with {{ }} around it outside of an expression. */
  const insert = (code: string) => {
    const v = view.current;
    if (!v) return;
    const { from, to } = v.state.selection.main;
    const inside = place(v.state.doc.toString(), from).in === "expr";
    const before = inside ? code : `{{ ${code}`;
    const after = inside ? "" : " }}";
    v.dispatch({
      changes: { from, to, insert: before + after },
      selection: { anchor: from + before.length },
      userEvent: "input.type",
    });
    v.focus();
  };

  // Escape closes a visible list of suggestions, otherwise the dialog – decided before the
  // editor sees the key, which would also use it to cancel a query that shows nothing yet.
  const onKeyDownCapture = (e: KeyboardEvent) => {
    if (e.key !== "Escape") return;
    const v = view.current;
    if (v && completionStatus(v.state) === "active") return;
    e.preventDefault();
    e.stopPropagation();
    actions.current.cancel();
  };
  // Ctrl+Enter applies (also from the search field). No key reaches the page behind the
  // dialog (Ctrl+S, F5, Delete …).
  const onKeyDown = (e: KeyboardEvent) => {
    keepFocusInDialog(e.nativeEvent); // its listener on the window does not see the key either
    e.stopPropagation();
    // Saving waits until the dialog is closed; the browser must not save the page either.
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") e.preventDefault();
    // F5 runs the workflow for its data ("Run (F5)" in "Try it"); it never reloads the page.
    if (matches(e, "tryIt")) {
      e.preventDefault();
      if (trial?.src.kind === "workflow") trial.src.onRun();
    }
    if (e.defaultPrevented) return;
    if (matches(e, "apply")) {
      e.preventDefault();
      actions.current.apply(textRef.current);
    }
  };

  const changed = text !== props.value;
  const after = tryOpen ? trial!.result?.afterVariables : undefined;
  const marks = useMemo(() => [...(changed ? [] : props.problems), ...(tryOpen ? trial!.marks : [])], [changed, props.problems, tryOpen, trial?.marks]);
  const tryStatus = trialStatus(trial);
  const replace = (from: number, to: number, insert: string) => {
    const v = view.current;
    if (!v) return;
    v.dispatch({ changes: { from, to, insert }, selection: { anchor: from + insert.length }, userEvent: "input.type" });
    v.focus();
  };
  // Problems are known for the text of the field; a changed text is checked when applied.
  const status = changed ? (
    "Checked when applied"
  ) : props.problems.length === 0 ? (
    <>
      <span className="text-success">✔</span> No problems
    </>
  ) : (
    <>
      <span className="text-status-failed">✖</span> {props.problems.length === 1 ? "1 problem" : `${props.problems.length} problems`}
    </>
  );

  return (
    <Modal
      label={`Edit ${props.label}`}
      onCancel={props.onCancel}
      onKeyDownCapture={onKeyDownCapture}
      onKeyDown={onKeyDown}
      className={
        "grid max-h-[calc(100vh-32px)] max-w-[calc(100vw-32px)] grid-rows-[auto_1fr_auto] overflow-hidden bg-popover text-popover-foreground " +
        (tryOpen ? "h-203 w-310" : "h-130 w-215")
      }
    >
      <div className="flex items-center gap-2.5 border-b border-border px-5 py-3.5">
        {!literal && (
          <span
            className="grid h-6 min-w-6 place-items-center rounded-full border-[1.5px] border-current bg-card px-1 text-xs font-bold"
            style={{ color: "var(--link-expression)" }}
          >
            ƒ
          </span>
        )}
        <h2 id="expression-dialog-title" className="m-0 text-md font-semibold">
          {props.label}
        </h2>
        <span className="font-mono text-2xs text-muted-foreground">
          {props.owner ? `${props.owner} · ` : ""}
          {props.fieldKey}
        </span>
        <CloseButton size="dialog" label="Close" onClick={props.onCancel} className="ml-auto" />
      </div>
      <div className={"grid min-h-0 " + (literal ? "grid-cols-1" : tryOpen ? "grid-cols-[1fr_272px]" : "grid-cols-[1fr_280px]")}>
        <div className={"flex min-h-0 min-w-0 flex-col px-5 py-4 " + (tryOpen ? "gap-2" : "gap-2.5")}>
          <div
            className={
              tryOpen
                ? "max-h-45 min-h-19 shrink-0 overflow-auto [&>div]:h-full [&_.cm-editor]:min-h-19 [&_.runnel-expr]:h-full"
                : "min-h-0 flex-1 [&>div]:h-full [&_.runnel-expr]:h-full"
            }
          >
            <ExpressionInput
              labelId="expression-dialog-title"
              value={props.value}
              invalid={tryOpen && !!trial!.result?.error && !trial!.failure}
              multiline={props.multiline}
              literal={literal}
              problems={marks}
              ctx={props.ctx}
              large
              viewRef={view}
              onChange={setText}
              onSubmit={() => actions.current.apply(textRef.current)}
              onCommit={() => undefined}
              testId="expression-dialog-editor"
            />
          </div>
          {after !== undefined && <AfterVariables text={after} mark={trial!.afterMark} />}
          {!literal && (
            <div className="flex flex-wrap gap-x-3 gap-y-1 text-2xs text-muted-foreground">
              <span>
                <Kbd>{"{{"}</Kbd> expression
              </span>
              <span>
                <Kbd>{"${"}</Kbd> variable
              </span>
              <span>
                <Kbd>Ctrl</Kbd>+<Kbd>Space</Kbd> suggestions
              </span>
              <span>Click an entry on the right{tryOpen && trial.source === "run" && trial.context?.data ? " or a value of the test data" : ""} to insert it</span>
            </div>
          )}
          {trial && <TryPanel trial={trial} owner={props.owner} onReplace={replace} onInsert={insert} />}
        </div>
        {!literal && <Reference ctx={props.ctx} onInsert={insert} />}
      </div>
      <div className="flex items-center gap-2 border-t border-border px-5 py-3">
        <span className="text-xs text-muted-foreground" data-testid="expression-dialog-status">
          {status}
          {tryStatus && <> · {tryStatus}</>}
          {!literal && <> · {keepsType(text) ? "result keeps its type" : "result is text"}</>}
        </span>
        <span className="flex-1" />
        <Button onClick={props.onCancel}>Cancel</Button>
        <Button kind="primary" onClick={() => props.onApply(text)}>
          Apply <span className="font-mono text-2xs opacity-75">{keyHint("apply")}</span>
        </Button>
      </div>
    </Modal>
  );
}

/** The text after ${…} (mockup E25, state limits): secrets as *** with a lock, an error there underlined. */
function AfterVariables(props: { text: string; mark: [number, number] | null }) {
  const t = props.text;
  const [from, to] = props.mark ?? [t.length, t.length];
  const masked = (s: string) =>
    s.split("***").flatMap((x, i) => [
      ...(i > 0
        ? [
            <span key={i} className="inline-flex items-center gap-0.75 text-muted-foreground">
              <LockIcon width={11} height={11} />
              ***
            </span>,
          ]
        : []),
      x,
    ]);
  return (
    <div data-testid="after-variables" className="flex items-baseline gap-2 text-2xs text-muted-foreground">
      <span className="shrink-0">After variables</span>
      <code className="font-mono text-foreground [overflow-wrap:anywhere]">
        {masked(t.slice(0, from))}
        {to > from && <span className="rx-error">{t.slice(from, to)}</span>}
        {masked(t.slice(to))}
      </code>
    </div>
  );
}

/** The searchable names and functions on the right; a click inserts one. */
function Reference(props: { ctx: ExprContext; onInsert: (code: string) => void }) {
  const [query, setQuery] = useState("");
  const groups = useMemo(() => reference(props.ctx), [props.ctx]);
  const q = query.trim().toLowerCase();
  const shown = groups
    .map(([g, entries]) => [g, q ? entries.filter((e) => (e.name + " " + e.description).toLowerCase().includes(q)) : entries] as const)
    .filter(([, entries]) => entries.length > 0);

  return (
    <div className="flex min-h-0 flex-col border-l border-border bg-sidebar">
      <SearchField
        label="Search names and functions"
        placeholder="Search names and functions"
        value={query}
        onChange={(e) => setQuery(e.target.value)}
        className="mx-3 mt-3 mb-2"
      />
      <div className="min-h-0 flex-1 overflow-auto px-2 pb-3 text-xs" role="list" aria-label="Reference">
        {shown.length === 0 && <p className="mx-2 my-2 text-muted-foreground">Nothing matches “{query}”.</p>}
        {shown.map(([group, entries]) => (
          <div key={group}>
            <h5 className="label-caps mx-2 mt-2.5 mb-1">{group}</h5>
            {entries.map((e) => (
              <button
                key={e.name}
                type="button"
                role="listitem"
                aria-label={`Insert ${e.insert.replace(/[.(]$/, "")}`}
                // Keeps the cursor of the editor where it is.
                onMouseDown={(ev) => ev.preventDefault()}
                onClick={() => props.onInsert(e.insert)}
                className="grid w-full cursor-pointer grid-cols-[1fr_auto] gap-x-2 rounded-sm border-0 bg-transparent px-2 py-1 text-left text-foreground hover:bg-sidebar-accent"
              >
                <span className="font-mono">{e.name}</span>
                <span className="font-mono text-2xs text-muted-foreground">{e.type}</span>
                <small className="col-span-2 text-2xs text-muted-foreground">{e.description}</small>
              </button>
            ))}
          </div>
        ))}
      </div>
    </div>
  );
}
