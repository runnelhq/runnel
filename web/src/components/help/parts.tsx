import { Fragment, useState, type ReactNode } from "react";
import type { CatalogKind } from "../../catalog";
import { helpType, showValue, type HelpField, type HelpKind } from "../../help";
import { CopyIcon, LockIcon } from "../Icons";

export const smallButton =
  "inline-flex h-6 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2 text-2xs font-medium text-foreground hover:bg-muted";

/**
 * A text of a connection type with names of its fields in the font of code (mockup E15f):
 * those in camel case (hostKey) and a field with its value (insecure: true); plain words
 * such as host or user stay text.
 */
export function CodeText(props: { text: string; names: string[] }) {
  const camel = props.names.filter((n) => /[A-Z]/.test(n));
  const alts = [...(props.names.length ? [`(?:${props.names.join("|")}): [\\w-]+`] : []), ...camel];
  if (alts.length === 0) return props.text;
  const parts = props.text.split(new RegExp(`\\b(${alts.join("|")})\\b`));
  return parts.map((p, i) =>
    i % 2 === 1 ? (
      <span key={i} className="font-mono">
        {p}
      </span>
    ) : (
      <Fragment key={i}>{p}</Fragment>
    ),
  );
}

export function Example(props: { snippet: string; type: string; children?: ReactNode }) {
  const [copied, setCopied] = useState(false);
  return (
    <>
      <pre data-testid="help-example" className="m-0 mb-2 overflow-auto rounded-md bg-muted px-3 py-2.5 font-mono text-xs leading-[1.6] text-foreground">
        {highlight(props.snippet)}
      </pre>
      <div className="mb-2 flex items-center gap-2">
        <button
          type="button"
          className={smallButton}
          onClick={() => {
            void navigator.clipboard?.writeText(props.snippet).then(() => setCopied(true));
          }}
        >
          <CopyIcon width={12} height={12} />
          {copied ? "Copied" : "Copy example"}
        </button>
        {props.children}
        <small className="ml-auto text-2xs text-muted-foreground">
          Also in the terminal: <span className="font-mono">runnel catalog {props.type}</span>
        </small>
      </div>
    </>
  );
}

/** The example with keys in medium weight, quoted texts muted and ${…} or {{ … }} in the colour of expressions. */
function highlight(snippet: string): ReactNode {
  return snippet
    .replace(/\n$/, "")
    .split("\n")
    .map((line, i) => {
      const m = /^(\s*(?:- )?[\w.-]+:)?(.*)$/.exec(line)!;
      const parts = m[2].split(/("(?:[^"\\]|\\.)*"|\$\{[^}]*\}|\{\{.*?\}\})/);
      return (
        <Fragment key={i}>
          {i > 0 && "\n"}
          {m[1] && <span className="font-medium">{m[1]}</span>}
          {parts.map((p, j) =>
            j % 2 === 0 ? (
              p
            ) : p.startsWith('"') ? (
              <span key={j} className="text-muted-foreground">
                {p}
              </span>
            ) : (
              <span key={j} className="rounded-[3px] bg-expression-soft text-expression">
                {p}
              </span>
            ),
          )}
        </Fragment>
      );
    });
}

/** A text of the reference; "the action <type>" or "the transform <type>" opens that help. */
export function RefText(props: { text: string; known: (type: string, kind: CatalogKind) => boolean; onOpen: (type: string, kind: HelpKind) => void }) {
  const parts = props.text.split(/\b((?:action|transform) [a-z][a-z0-9-]*\.[a-z0-9.-]*[a-z0-9])/);
  return parts.map((p, i) => {
    const m = i % 2 === 1 ? /^(action|transform) (.*)$/.exec(p) : null;
    const kind: CatalogKind = m?.[1] === "action" ? "workflow" : "pipeline";
    if (!m || !props.known(m[2], kind)) return <Fragment key={i}>{p}</Fragment>;
    return (
      <Fragment key={i}>
        {m[1]}{" "}
        <button
          type="button"
          onClick={() => props.onOpen(m[2], kind)}
          className="cursor-pointer border-0 bg-transparent p-0 text-primary underline underline-offset-2"
        >
          {m[2]}
        </button>
      </Fragment>
    );
  });
}

export function Th(props: { width?: number; children: ReactNode }) {
  return (
    <th
      style={props.width ? { width: props.width } : undefined}
      className="border-b border-border pt-1 pr-2 pb-1.25 text-left text-[10px] font-semibold tracking-[.06em] whitespace-nowrap text-muted-foreground uppercase"
    >
      {props.children}
    </th>
  );
}

export function FieldTable(props: { widths: [number, number]; children: ReactNode }) {
  return (
    <table className="w-full border-collapse text-xs">
      <thead>
        <tr>
          <Th width={props.widths[0]}>Name</Th>
          <Th width={props.widths[1]}>Type</Th>
          <Th width={60}>Default</Th>
          <Th>Description</Th>
        </tr>
      </thead>
      <tbody>{props.children}</tbody>
    </table>
  );
}

export function Chip(props: { def?: boolean; children: ReactNode }) {
  return (
    <span
      className={
        "mr-0.75 mb-0.75 inline-block rounded-sm border bg-muted px-1.25 font-mono text-[10px] leading-4 " + (props.def ? "border-primary" : "border-border")
      }
    >
      {props.children}
    </span>
  );
}

export function FieldRow(props: { f: HelpField; last: boolean }) {
  const { f } = props;
  const s = f.schema;
  const b = props.last ? "" : " border-b border-border";
  const only = Object.entries(s["x-runnel-only"] ?? {});
  return (
    <tr data-testid={`help-field-${f.name}`}>
      <td className={"py-1.5 pr-2 align-top font-mono text-xs font-medium whitespace-nowrap" + b} style={f.depth ? { paddingLeft: 4 + 14 * (f.depth - 1) } : undefined}>
        {f.depth > 0 && (
          <span className="inline-block w-3.5 text-muted-foreground" title={f.where}>
            └
          </span>
        )}
        {f.name}
        {f.required && (
          <>
            <span className="font-bold text-destructive" title="Required">
              *
            </span>
            <small className="mt-px block font-sans text-[10px] font-normal text-muted-foreground">required</small>
          </>
        )}
      </td>
      <td className={"py-1.5 pr-2 align-top font-mono text-2xs whitespace-nowrap text-muted-foreground" + b}>
        {s.format === "runnel-secret" && <LockIcon width={12} height={12} className="mr-1 inline align-[-2px]" />}
        {helpType(s)}
      </td>
      <td className={"py-1.5 pr-2 align-top font-mono text-2xs whitespace-nowrap" + b}>
        {s.default !== undefined ? showValue(s.default) : <span className="font-sans text-muted-foreground">–</span>}
      </td>
      <td className={"py-1.5 pr-2 align-top leading-[1.45]" + b}>
        {s.description}
        {s.enum && (
          <div className="mt-1">
            {s.enum.map((v) => (
              <Chip key={String(v)} def={v === s.default}>
                {showValue(v)}
              </Chip>
            ))}
          </div>
        )}
        {s.examples?.length ? (
          <div className="mt-0.5 text-2xs text-muted-foreground">
            e.g. <span className="font-mono text-foreground">{showValue(s.examples[0])}</span>
          </div>
        ) : null}
        {only.length > 0 && (
          <div className="mt-0.5 text-2xs text-muted-foreground">
            Only with{" "}
            <span className="font-mono">{only.map(([k, vs]) => `${k}: ${vs.map(showValue).join(", ")}`).join("; ")}</span>
          </div>
        )}
      </td>
    </tr>
  );
}

/** The parts of a text that match one of the words, marked (the search of the help). */
export function Marked(props: { text: string; words: string[] }) {
  const esc = props.words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
  const parts = props.text.split(new RegExp(`(${esc.join("|")})`, "i"));
  return parts.map((p, i) =>
    i % 2 === 1 ? (
      <b key={i} className="rounded-[2px] bg-ring/20 font-[inherit]">
        {p}
      </b>
    ) : (
      <Fragment key={i}>{p}</Fragment>
    ),
  );
}
