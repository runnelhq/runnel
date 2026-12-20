import { useState, type ReactNode } from "react";
import { useCatalog } from "../../catalog";
import { keyPath, plural, typeOf, type StepData, type Truncation } from "../../stepdata";
import { ChevronIcon, LockIcon } from "../Icons";
import { cutText, preview } from "./data";
import { smallButton } from "./styles";
import { CutNote, PaneHead } from "./ui";

interface InputContext {
  sources: Record<string, string>;
  secrets: Set<string>;
  cuts: Truncation[];
}

export function InputPane(props: { data: StepData; entryMode: boolean; environment: string; forEach: boolean }) {
  const { data } = props;
  const schema = useCatalog("workflow").get(data.type)?.schema?.properties ?? {};
  const [defaults, setDefaults] = useState(false);
  const [connOpen, setConnOpen] = useState(false);
  const [rowOpen, setRowOpen] = useState(false);
  const order = Object.keys(schema);
  const input = data.input ?? {};
  const keys = Object.keys(input).sort((a, b) => (order.indexOf(a) + 1 || 999) - (order.indexOf(b) + 1 || 999));
  const unset = Object.entries(schema).filter(([k, s]) => s.default !== undefined && !(k in input));
  const ctx: InputContext = { sources: data.inputSources ?? {}, secrets: new Set(data.secrets), cuts: (data.truncated ?? []).filter((c) => c.part === "input") };
  const c = data.connection;
  const row = data.row;
  return (
    <div className="flex min-h-0 min-w-0 flex-col">
      <PaneHead title="Input" sub={<><span className="font-mono">with:</span> as it reached the step</>}>
        {unset.length > 0 && data.input && (
          <button type="button" title="Also show fields with their default value" onClick={() => setDefaults(!defaults)} className={smallButton + " border-transparent bg-transparent text-muted-foreground"}>
            {defaults ? "Hide defaults" : `+ ${plural(unset.length, "default")}`}
          </button>
        )}
      </PaneHead>
      <div data-testid="data-input" className="min-h-0 flex-1 overflow-auto border-t border-border">
        <CutNote cuts={ctx.cuts} part="Input" />
        {row !== undefined && (
          <>
            <Group open={rowOpen} onToggle={() => setRowOpen(!rowOpen)} right={typeof row === "object" && row ? plural(Object.keys(row).length, "key") : typeOf(row)}>
              row <span className="truncate font-mono font-medium text-foreground">{preview(row)}</span>
            </Group>
            {rowOpen && row && typeof row === "object" && <InputEntries obj={row as Record<string, unknown>} path="row" depth={1} ctx={{ sources: {}, secrets: new Set(), cuts: [] }} />}
          </>
        )}
        {!data.input && (
          <p className="m-0 px-3 py-2 text-2xs text-muted-foreground">
            {props.forEach && !props.entryMode ? "Each entry has an input of its own: choose Entry to see it." : data.dropped ? "Not kept: the run reached its limit of 20 MB." : "No input."}
          </p>
        )}
        {keys.map((k) => (
          <div key={k}>
            <InputEntry name={k} value={input[k]} path={keyPath("", k)} depth={0} ctx={ctx} />
            {k === "connection" && c && (
              <>
                <Group open={connOpen} onToggle={() => setConnOpen(!connOpen)} right={`${c.type} · as resolved for ${props.environment || "the run"}`}>
                  Connection <span className="font-mono font-medium text-foreground">{c.name}</span>
                </Group>
                {connOpen && <InputEntries obj={c.with} path="" depth={1} ctx={{ sources: {}, secrets: new Set(c.secrets), cuts: [] }} />}
              </>
            )}
          </div>
        ))}
        {defaults && unset.map(([k, s]) => <InputEntry key={k} name={k} value={s.default} path={k} depth={0} ctx={ctx} isDefault />)}
      </div>
    </div>
  );
}

function Group(props: { open: boolean; onToggle: () => void; right: string; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-expanded={props.open}
      onClick={props.onToggle}
      className="flex h-6.5 w-full cursor-pointer items-center gap-1.5 border-0 border-b border-border bg-muted px-3 text-left text-2xs font-semibold text-muted-foreground"
    >
      <ChevronIcon open={props.open} width={11} height={11} className="shrink-0" />
      {props.children}
      <span className="ml-auto shrink-0 font-normal">{props.right}</span>
    </button>
  );
}

function InputEntries(props: { obj: Record<string, unknown> | unknown[]; path: string; depth: number; ctx: InputContext }) {
  const list = Array.isArray(props.obj) ? props.obj.map((v, i) => [i, v] as const) : Object.entries(props.obj);
  return list.map(([k, v]) => <InputEntry key={k} name={typeof k === "number" ? `[${k}]` : k} value={v} path={keyPath(props.path, k)} depth={props.depth} ctx={props.ctx} />);
}

function InputEntry(props: { name: string; value: unknown; path: string; depth: number; ctx: InputContext; isDefault?: boolean }) {
  const { value, ctx, path } = props;
  const [open, setOpen] = useState(true);
  const secret = ctx.secrets.has(path);
  const t = typeOf(value);
  const group = !secret && (t === "object" || t === "list");
  const src = ctx.sources[path];
  const size = group ? (t === "list" ? plural((value as unknown[]).length, "entry", "entries") : plural(Object.keys(value as object).length, "key")) : "";
  return (
    <>
      <div data-testid={`input-${path}`} className="grid grid-cols-[112px_1fr] gap-2 border-b border-border px-3 py-1 text-2xs">
        <span title={props.name} className={"truncate pt-px font-mono " + (props.depth > 0 ? "text-muted-foreground" : "font-medium")} style={{ paddingLeft: props.depth * 12 }}>
          {props.depth > 0 ? "└ " : ""}
          {props.name}
        </span>
        <span className="min-w-0 font-mono [overflow-wrap:anywhere]">
          {secret ? (
            <span className="inline-flex items-center gap-1.25" title="The value never leaves the server">
              <LockIcon width={12} height={12} className="text-muted-foreground" />
              <span className="tracking-[.1em]">***</span>
              {typeof value === "string" && value.includes("${") && <span className="text-[10px] text-expression">{value}</span>}
            </span>
          ) : group ? (
            <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 font-sans text-2xs text-muted-foreground">
              {size}
              <ChevronIcon open={open} width={10} height={10} />
            </button>
          ) : t === "string" ? (
            <LongText text={value as string} cut={ctx.cuts.find((c) => c.path === path)} />
          ) : (
            <span className={t === "null" ? "font-sans text-muted-foreground italic" : "text-expression"}>{String(value ?? "null")}</span>
          )}
          {props.isDefault && <span className="ml-1.5 font-sans text-muted-foreground">default</span>}
          {src && (
            <span title={src} className="mt-px block truncate text-[10px] whitespace-nowrap text-expression">
              <span className="font-sans text-muted-foreground">from </span>
              {src}
            </span>
          )}
        </span>
      </div>
      {group && open && <InputEntries obj={value as Record<string, unknown>} path={path} depth={props.depth + 1} ctx={ctx} />}
    </>
  );
}

/** A text of the input; more than 3 lines or 300 characters are cut with "Show all". */
function LongText(props: { text: string; cut?: Truncation }) {
  const [all, setAll] = useState(false);
  const lines = props.text.replace(/\n$/, "").split("\n").length;
  const long = lines > 3 || props.text.length > 300;
  if (lines > 1 && !long) return <span className="block whitespace-pre-wrap">{props.text.replace(/\n$/, "")}</span>;
  if (!long) return <span>"{props.text}"</span>;
  return (
    <>
      <span className={"block whitespace-pre-wrap " + (all ? "" : "max-h-12 overflow-hidden")}>{props.text}</span>
      <span className="mt-0.5 inline-flex gap-1 font-sans text-[10px] text-muted-foreground">
        {props.text.length > 300 ? plural(props.text.length, "character") : plural(lines, "line")}
        {props.cut && ` · ${cutText(props.cut)} kept`} ·
        <button type="button" onClick={() => setAll(!all)} className="cursor-pointer border-0 bg-transparent p-0 text-[10px] font-medium text-primary underline underline-offset-2">
          {all ? "Show less" : "Show all"}
        </button>
      </span>
    </>
  );
}
