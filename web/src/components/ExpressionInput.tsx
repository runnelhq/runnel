import { useContext, useEffect, useEffectEvent, useRef, type MutableRefObject } from "react";
import { keyHint } from "../shortcuts";
import {
  autocompletion,
  closeCompletion,
  completionKeymap,
  completionStatus,
  startCompletion,
  type Completion,
  type CompletionContext,
} from "@codemirror/autocomplete";
import { defaultKeymap, history, historyKeymap } from "@codemirror/commands";
import { EditorState, StateEffect, StateField, type Extension, type Range } from "@codemirror/state";
import {
  Decoration,
  EditorView,
  hoverTooltip,
  keymap,
  lineNumbers as lineNumbersExt,
  placeholder as placeholderExt,
  showTooltip,
  ViewPlugin,
  type DecorationSet,
  type Tooltip,
  type ViewUpdate,
} from "@codemirror/view";
import { describe, extraRoots, scan, suggest, tokens, type ExprContext, type Located, type TokenKind } from "../expressions";
import { applyDelay, ReadOnly, WaitingInputs } from "./properties/types";
import { LargerIcon } from "./Icons";
import { IconButton } from "./ui/Button";

/** Classes of the tokens (index.css, section "Expression editor"). */
const tokenClass: Record<TokenKind, string> = {
  expr: "rx-expr",
  brace: "rx-brace",
  var: "rx-var",
  root: "rx-root",
  fn: "rx-fn",
  string: "rx-string",
  number: "rx-number",
};

/** A suggestion with a warning before its detail (keys of the state, S165). */
type Option = Completion & { warning?: string };

const kindLetter: Record<string, string> = { param: "P", variable: "V", field: "R", function: "ƒ", root: "C", pattern: "“" };

/** Highlights again after the names of the context changed (record, E33). */
const rehighlight = StateEffect.define<null>();

/** Highlights ${…} and {{ … }} and the parts of expressions; record only where the context has it (E33). */
const highlight = (ctx: { current: ExprContext }) =>
  ViewPlugin.fromClass(
  class {
    decorations: DecorationSet;
    constructor(view: EditorView) {
      this.decorations = this.build(view);
    }
    update(u: ViewUpdate) {
      if (u.docChanged || u.transactions.some((t) => t.effects.some((e) => e.is(rehighlight)))) this.decorations = this.build(u.view);
    }
    build(view: EditorView) {
      const marks: Range<Decoration>[] = tokens(view.state.doc.toString(), extraRoots(ctx.current))
        .filter((t) => t.to > t.from)
        .map((t) => Decoration.mark({ class: tokenClass[t.kind] }).range(t.from, t.to));
      return Decoration.set(marks, true);
    }
  },
  { decorations: (v) => v.decorations },
);

/** Problems located in the value: wavy underline and the message on hover. */
const setProblems = StateEffect.define<Located[]>();
const problemField = StateField.define<{ list: Located[]; deco: DecorationSet }>({
  create: () => ({ list: [], deco: Decoration.none }),
  update(value, tr) {
    for (const e of tr.effects) {
      if (e.is(setProblems)) {
        const len = tr.state.doc.length;
        const ranges = e.value
          .filter((p) => p.from < p.to && p.to <= len)
          .map((p) => Decoration.mark({ class: p.bracket ? "rx-bracket" : "rx-error", attributes: { title: p.message } }).range(p.from, p.to));
        return { list: e.value, deco: Decoration.set(ranges, true) };
      }
    }
    // Typing changes the value; the marks follow it until the next check.
    return tr.docChanged ? { list: value.list, deco: value.deco.map(tr.changes) } : value;
  },
  provide: (f) => EditorView.decorations.from(f, (v) => v.deco),
});

function el(tag: string, cls: string, text?: string) {
  const e = document.createElement(tag);
  e.className = cls;
  if (text !== undefined) e.textContent = text;
  return e;
}

/** A tooltip above a name with a head and a text. */
function tip(pos: number, end: number, head: string, body: string): Tooltip {
  return {
    pos,
    end,
    above: true,
    create: () => {
      const dom = el("div", "rx-hover");
      dom.append(el("div", "rx-hover-head", head), el("div", "rx-hover-text", body));
      return { dom };
    },
  };
}

/** The extensions that need the context of the field (reference, parameters, actions). */
function contextual(ctx: { current: ExprContext }): Extension {
  const complete = (c: CompletionContext) => {
    const s = suggest(c.state.doc.toString(), c.pos, ctx.current, c.explicit);
    if (!s || s.options.length === 0) return null;
    const options: Option[] = s.options.map((o, i) => ({
      label: o.label,
      apply: o.back
        ? (view: EditorView, _c: Completion, from: number, to: number) =>
            view.dispatch({ changes: { from: from - o.back!, to, insert: o.apply }, selection: { anchor: from - o.back! + o.apply.length }, userEvent: "input.complete" })
        : o.apply,
      detail: o.detail,
      info: o.info,
      type: o.kind,
      warning: o.warning,
      boost: -i, // keep the order of the reference
    }));
    return { from: s.from, options, validFor: /^[\w:]*$/ };
  };

  // Signature help while the cursor is in the arguments of a function.
  const signature = StateField.define<Tooltip | null>({
    create: () => null,
    update(_, tr) {
      const pos = tr.state.selection.main.head;
      const { call } = scan(tr.state.doc.toString(), pos);
      const doc = call && ctx.current.ref.functions.find((f) => f.name === call.name);
      if (!call || !doc?.signature) return null;
      const arg = call.arg;
      // Above the line, so that the suggestions below stay visible.
      return {
        pos,
        above: true,
        create: () => {
          const dom = el("div", "rx-signature");
          const sig = el("div", "rx-signature-head");
          const args = doc.signature!.slice(doc.name.length + 1, -1).split(", ");
          sig.append(doc.name + "(");
          args.forEach((a, i) => {
            if (i > 0) sig.append(", ");
            sig.append(el("span", i === arg ? "rx-signature-current" : "", a));
          });
          sig.append(") → " + doc.type);
          dom.append(sig, el("div", "rx-signature-text", doc.description));
          return { dom };
        },
      };
    },
    provide: (f) => showTooltip.from(f),
  });

  // Pointing at a variable shows its value, at a function its signature, at a named value its type (S133b).
  const hover = hoverTooltip((view, pos) => {
    const text = view.state.doc.toString();
    const t = tokens(text).find((x) => (x.kind === "var" || x.kind === "fn") && x.from <= pos && pos <= x.to);
    if (!t) {
      const named = describe(text, pos, ctx.current);
      return named && tip(named.from, named.to, named.head, named.body);
    }
    const word = text.slice(t.from, t.to);
    let head: string, body: string;
    if (t.kind === "fn") {
      const f = ctx.current.ref.functions.find((d) => d.name === word);
      if (!f) return null;
      head = f.signature ?? f.name;
      body = f.description;
    } else {
      const name = word.replace(/^\$\{|\}$/g, "");
      const prm = ctx.current.params.find((p) => p.name === name);
      const v = ctx.current.ref.variables.find((x) => x.name === name);
      if (prm) {
        head = `${word} – parameter`;
        body = prm.default ? `Default ${prm.default}` : "Given when the workflow starts";
      } else if (v) {
        head = `${word} = ${v.value}`;
        body = `Variable · ${v.source}`;
      } else if (name.startsWith("env:")) {
        head = word;
        body = "Environment variable of the operating system";
      } else {
        return null;
      }
    }
    return tip(t.from, t.to, head, body);
  });

  return [
    autocompletion({
      override: [complete],
      icons: false,
      addToOptions: [
        { render: (c) => (c.type === "key" ? null : el("span", "rx-kind", kindLetter[c.type ?? ""] ?? "")), position: 20 },
        { render: (c: Option) => (c.warning ? el("span", "rx-warning", c.warning) : null), position: 75 },
      ],
      tooltipClass: () => "rx-complete",
    }),
    signature,
    hover,
  ];
}

/** Typing "{{" adds the closing "}}", typing "${" the closing "}"; suggestions open. */
const autoClose = EditorView.inputHandler.of((view, from, to, text) => {
  if (text !== "{" || from !== to) return false;
  const before = view.state.doc.sliceString(Math.max(0, from - 1), from);
  const after = view.state.doc.sliceString(from, from + 2);
  let insert: string, cursor: number;
  if (before === "{" && !after.startsWith("}")) {
    insert = "{  }}";
    cursor = from + 2;
  } else if (before === "$" && !after.startsWith("}")) {
    insert = "{}";
    cursor = from + 1;
  } else {
    return false;
  }
  view.dispatch({ changes: { from, insert }, selection: { anchor: cursor }, userEvent: "input.type" });
  startCompletion(view);
  return true;
});

/** A single-line field turns line breaks (e.g. pasted) into spaces. */
const singleLine = EditorState.transactionFilter.of((tr) => {
  if (!tr.docChanged || tr.newDoc.lines === 1) return tr;
  const text = tr.newDoc.toString().replace(/\r?\n/g, " ");
  return [tr, { changes: { from: 0, to: tr.newDoc.length, insert: text }, sequential: true }];
});

export interface ExpressionInputProps {
  /** id of the label (aria-labelledby). */
  labelId: string;
  value: string;
  invalid: boolean;
  placeholder?: string;
  multiline?: boolean;
  /** Problems of this field, located in the value. */
  problems: Located[];
  ctx: ExprContext;
  onCommit: (value: string) => void;
  testId?: string;
  /** Takes the focus when it appears. */
  autoFocus?: boolean;
  /** Shows a button (and Ctrl+Shift+E) to open the larger editor (roadmap S35b). */
  onExpand?: (text: string) => void;
  /** The larger editor: line numbers, focus at the end, no commit after a pause or on leaving. */
  large?: boolean;
  /** Passed as written, e.g. SQL: variables and expressions are neither offered nor marked. */
  literal?: boolean;
  /** Called with the text after every change. */
  onChange?: (value: string) => void;
  /** Ctrl+Enter, e.g. Apply in the larger editor (before CodeMirror's own binding). */
  onSubmit?: () => void;
  /** Receives the editor, e.g. to insert text from the reference. */
  viewRef?: MutableRefObject<EditorView | null>;
}

/**
 * A text field with ${…} variables and {{ … }} expressions (roadmap S35a, mockup
 * design/mockups/s35-expressions.html): highlighting, suggestions after "{{", "${" and
 * ".", or with Ctrl+Space, signature help, problems at their position. Like the other
 * fields of the panel, it applies its value after a pause in typing and when it is left.
 */
export function ExpressionInput(props: ExpressionInputProps) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const ctx = useRef(props.ctx);
  ctx.current = props.ctx;
  const commitRef = useRef(props.onCommit);
  commitRef.current = props.onCommit;
  const changeRef = useRef(props.onChange);
  changeRef.current = props.onChange;
  const expandRef = useRef(props.onExpand);
  expandRef.current = props.onExpand;
  const submitRef = useRef(props.onSubmit);
  submitRef.current = props.onSubmit;
  const large = props.large ?? false;
  const literal = props.literal ?? false;
  const committed = useRef(props.value);
  const readOnly = useContext(ReadOnly);
  const waiting = useContext(WaitingInputs);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  // The editor is created again only for these four; value, problems and context follow in the effects below.
  const initial = useEffectEvent(() => ({ value: props.value, placeholder: props.placeholder, labelId: props.labelId, viewRef: props.viewRef, autoFocus: props.autoFocus }));
  useEffect(() => {
    const init = initial();
    const commit = () => {
      clearTimeout(timer.current ?? undefined);
      timer.current = null;
      const v = view.current?.state.doc.toString() ?? committed.current;
      if (v === committed.current) return;
      committed.current = v;
      commitRef.current(v);
    };
    const v = new EditorView({
      parent: host.current!,
      state: EditorState.create({
        doc: init.value,
        extensions: [
          history(),
          keymap.of([
            ...completionKeymap,
            {
              key: "Mod-Enter",
              run: () => {
                if (!submitRef.current) return false;
                submitRef.current();
                return true;
              },
            },
            {
              key: "Mod-Shift-e",
              run: () => {
                if (!expandRef.current) return false;
                commit();
                expandRef.current(view.current?.state.doc.toString() ?? committed.current);
                return true;
              },
            },
            ...(props.multiline || large
              ? []
              : [
                  {
                    key: "Enter",
                    // Always handled here: the default is a line break, which singleLine turns into
                    // a space. While suggestions are only being looked for, Enter applies the value.
                    run: (view: EditorView) => {
                      if (completionStatus(view.state) !== "active") commit();
                      return true;
                    },
                  },
                ]),
            ...historyKeymap,
            ...defaultKeymap,
          ]),
          props.multiline ? [] : singleLine,
          large ? lineNumbersExt() : [],
          EditorView.lineWrapping,
          literal ? [] : [autoClose, highlight(ctx), contextual(ctx)],
          problemField,
          init.placeholder ? placeholderExt(init.placeholder) : [],
          readOnly ? [EditorState.readOnly.of(true), EditorView.editable.of(false)] : [],
          EditorView.contentAttributes.of({
            "aria-labelledby": init.labelId,
            "aria-multiline": props.multiline ? "true" : "false",
            spellcheck: "false",
          }),
          EditorView.updateListener.of((u) => {
            if (u.docChanged) changeRef.current?.(u.state.doc.toString());
            if (large) return;
            if (u.docChanged && u.transactions.some((t) => t.isUserEvent("input") || t.isUserEvent("delete") || t.isUserEvent("undo") || t.isUserEvent("redo"))) {
              clearTimeout(timer.current ?? undefined);
              timer.current = setTimeout(commit, applyDelay);
            }
          }),
          // Applied on the DOM event: CodeMirror reports a lost focus a little later, after
          // a click on another control (e.g. a condition button) has already changed the file.
          EditorView.domEventHandlers({
            blur: (_, view) => {
              closeCompletion(view);
              if (!large) commit();
            },
          }),
        ],
      }),
    });
    view.current = v;
    // The parent's handle on this editor (not a node rendered by React): cleared again below.
    const handle = init.viewRef;
    if (handle) handle.current = v;
    if (large || init.autoFocus) {
      v.focus();
      v.dispatch({ selection: { anchor: v.state.doc.length } });
    }
    // Saving applies a change still waiting for the pause (#556).
    const done = waiting.add(() => {
      if (timer.current && !large) commit();
    });
    return () => {
      done();
      if (handle?.current === v) handle.current = null;
      // A change still waiting for the pause is applied when the field goes away.
      if (timer.current && !large) commit();
      v.destroy();
      view.current = null;
    };
  }, [props.multiline, large, literal, readOnly, waiting]);

  // Changes from outside (e.g. after undo or a reload) replace the text unless it is being edited.
  useEffect(() => {
    committed.current = props.value;
    const v = view.current;
    if (!v || v.hasFocus || v.state.doc.toString() === props.value) return;
    v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: props.value } });
  }, [props.value]);

  useEffect(() => {
    view.current?.dispatch({ effects: setProblems.of(props.problems) });
  }, [props.problems]);

  const hasRecord = !!props.ctx.record;
  useEffect(() => {
    view.current?.dispatch({ effects: rehighlight.of(null) });
  }, [hasRecord]);

  return (
    <div className="relative" data-testid={props.testId}>
      <div
        ref={host}
        data-invalid={props.invalid || undefined}
        className={"runnel-expr" + (props.multiline ? " runnel-expr-area" : "") + (large ? " runnel-expr-large" : "") + (props.onExpand ? " runnel-expr-expandable" : "")}
      />
      {props.onExpand && (
        <IconButton
          size={20}
          label="Open the larger editor"
          keys={keyHint("expressionEditor")}
          // Keeps the focus (and the text being typed) in the field until the click.
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => {
            const text = view.current?.state.doc.toString() ?? props.value;
            view.current?.contentDOM.blur();
            props.onExpand?.(text);
          }}
          className="absolute top-1.25 right-1.25"
        >
          <LargerIcon width={13} height={13} />
        </IconButton>
      )}
    </div>
  );
}
