import { useState } from "react";
import { joinPath, keyPath, plural, typeOf, type StepData } from "../../stepdata";
import { CopyIcon } from "../Icons";
import { findTable, type TableData } from "./data";
import { copy, segment, smallButton } from "./styles";
import { Tree } from "./Tree";
import { CutNote, Note, PaneHead } from "./ui";

const viewKey = "runnel.data.view";
type View = "tree" | "table" | "json";

export function OutputPane(props: { data: StepData; base: string; entryMode: boolean }) {
  const { data } = props;
  const [view, setView] = useState<View>(() => {
    try {
      const v = localStorage.getItem(viewKey);
      return v === "table" || v === "json" ? v : "tree";
    } catch {
      return "tree";
    }
  });
  const [path, setPath] = useState<string | null>(null);
  const choose = (v: View) => {
    setView(v);
    try {
      localStorage.setItem(viewKey, v);
    } catch {
      // only a convenience
    }
  };
  // An entry of forEach as in results.<id>.output.items[i] (KONZEPT 12.1).
  const value = props.entryMode ? { row: data.row, success: data.entryStatus === "succeeded", output: data.output ?? null, error: data.error ?? "" } : data.output;
  const cuts = (data.truncated ?? []).filter((c) => c.part === "output");
  const table = view === "table" ? findTable(value) : null;
  const sub = (
    <>
      <span className="font-mono">result.output</span>
      {props.entryMode && ` › entry ${data.entry}`}
      {table && (
        <>
          {" › "}
          <span className="font-mono">{table.rel || "output"}</span> · {plural(table.list.length, "entry", "entries")} · {plural(table.columns.length, "column")}
        </>
      )}
    </>
  );
  const select = (rel: string) => setPath(joinPath(props.base, rel));
  return (
    <>
      <PaneHead title="Output" sub={sub}>
        <div role="group" aria-label="View" className="inline-flex gap-0.5 rounded-md border border-border bg-muted p-0.5">
          {(["tree", "table", "json"] as const).map((v) => (
            <button key={v} type="button" aria-pressed={view === v} onClick={() => choose(v)} className={segment}>
              {v === "json" ? "JSON" : v[0].toUpperCase() + v.slice(1)}
            </button>
          ))}
        </div>
        <button type="button" title="Copy the output as JSON" onClick={() => copy(JSON.stringify(value ?? null, null, 2))} className={smallButton}>
          <CopyIcon width={12} height={12} />
          Copy
        </button>
      </PaneHead>
      <CutNote cuts={cuts} part="Output" />
      {data.dropped && (
        <Note tone="warn" flat>
          <b className="font-semibold">Not kept:</b> the run reached its limit of 20 MB for the data of its steps; this step keeps only status, attempts and error.
        </Note>
      )}
      <div data-testid="data-output" className="min-h-0 flex-1 overflow-auto border-t border-border">
        {value === undefined || value === null ? (
          <p className="m-0 px-3 py-2 text-2xs text-muted-foreground">No output.</p>
        ) : view === "json" ? (
          <JSONView value={value} />
        ) : view === "table" ? (
          table ? (
            <Table table={table} selected={path} base={props.base} onSelect={select} />
          ) : (
            <p className="m-0 px-3 py-2 text-2xs text-muted-foreground">Table shows a list of objects; this output has none.</p>
          )
        ) : (
          <Tree value={value} cuts={cuts} selected={path} base={props.base} onSelect={select} open={props.entryMode ? ["output"] : []} />
        )}
      </div>
      <div className="flex h-8 shrink-0 items-center gap-1.5 border-t border-border bg-muted pr-2 pl-3 text-2xs whitespace-nowrap text-muted-foreground">
        <span>Path</span>
        {path ? (
          <span data-testid="data-path" title={path} className="min-w-0 truncate rounded-sm bg-expression-soft px-1.5 py-px font-mono text-expression">
            {path}
          </span>
        ) : (
          <span className="truncate">Click a value to show its path for expressions</span>
        )}
        <span className="flex-1" />
        <button type="button" disabled={!path} onClick={() => path && copy(path)} className={smallButton}>
          <CopyIcon width={12} height={12} />
          Copy path
        </button>
        <button type="button" disabled={!path} title="Copy as {{ … }} to paste into a field" onClick={() => path && copy(`{{ ${path} }}`)} className={smallButton}>
          {"{{ }}"}
        </button>
      </div>
    </>
  );
}

function Table(props: { table: TableData; selected: string | null; base: string; onSelect: (rel: string) => void }) {
  const { rel, list, columns } = props.table;
  const th = "sticky top-0 z-[1] h-7.5 border-r border-b border-border bg-muted px-2.5 text-left text-2xs font-medium whitespace-nowrap";
  const td = "h-6 max-w-45 cursor-pointer truncate border-r border-b border-border px-2.5 font-mono text-2xs whitespace-nowrap";
  return (
    <table aria-label="Output as table" className="min-w-full border-collapse">
      <thead>
        <tr>
          <th className={th + " w-9 text-right text-muted-foreground"}>#</th>
          {columns.map(([c, t]) => (
            <th key={c} className={th}>
              {c}
              <span className="block font-mono text-[10px] leading-none font-normal text-muted-foreground">{t}</span>
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {list.slice(0, 1000).map((o, i) => (
          <tr key={i} className="hover:bg-muted">
            <td className={td + " text-right text-muted-foreground tabular-nums"}>{i}</td>
            {columns.map(([c]) => {
              const v = o[c];
              const t = typeOf(v);
              const cell = keyPath(`${rel}[${i}]`, c);
              const on = props.selected === joinPath(props.base, cell);
              return (
                <td
                  key={c}
                  title={t === "object" || t === "list" ? JSON.stringify(v) : String(v ?? "null")}
                  aria-selected={on}
                  onClick={() => props.onSelect(cell)}
                  className={
                    td +
                    (t === "object" || t === "list" || t === "null" ? " font-sans text-muted-foreground italic" : t === "integer" || t === "number" ? " text-right tabular-nums" : "") +
                    (on ? " bg-accent text-accent-foreground outline-2 -outline-offset-2 outline-ring" : "")
                  }
                >
                  {t === "object" ? "{ … }" : t === "list" ? "[ … ]" : String(v ?? "null")}
                </td>
              );
            })}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

/** The output as JSON: keys stand out, numbers and true/false/null in the colour of expressions. */
function JSONView(props: { value: unknown }) {
  const text = JSON.stringify(props.value, null, 2);
  const parts = text.split(/("(?:[^"\\]|\\.)*"(?=:)|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|\btrue\b|\bfalse\b|\bnull\b)/g);
  return (
    <pre data-testid="data-json" className="m-0 px-3 py-2 font-mono text-2xs leading-relaxed text-foreground">
      {parts.map((p, i) => (i % 2 === 0 ? p : p.startsWith('"') ? <span key={i} className="font-medium">{p}</span> : <span key={i} className="text-expression">{p}</span>))}
    </pre>
  );
}
