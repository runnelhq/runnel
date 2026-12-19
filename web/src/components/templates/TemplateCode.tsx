import { highlightLine } from "../../yaml";
import { tokenClass } from "../CodeView";

// The name in a text with {name} replaced: between these marks, so that it can be
// highlighted after the YAML highlighting split the line.
const open = "\u0001";
const close = "\u0002";
const namePattern = /(?<!\{)\{name\}(?!\})/g;

/** Replaces {name} like the server and marks where (see Named). */
export const markName = (text: string, name: string) => text.replace(namePattern, open + name + close);

/** Text with marked names (markName): the name highlighted, as it will be written. */
export function Named(props: { text: string }) {
  const parts = props.text.split(new RegExp(`(${open}[^${close}]*${close})`));
  return (
    <>
      {parts.map((p, i) =>
        p.startsWith(open) ? (
          <span key={i} data-testid="template-name" className="rounded-[2px] bg-accent text-accent-foreground">
            {p.slice(1, -1)}
          </span>
        ) : (
          p
        ),
      )}
    </>
  );
}

/**
 * A file of a template as it will be written (mockup E32b, state files): line numbers,
 * YAML highlighted, the name marked; added lines green, marked lines (a trigger that is
 * off, a program that runs) in the warning colour.
 */
export function TemplateCode(props: { text: string; name: string; added?: Set<number>; marked?: Set<number> }) {
  const lines = markName(props.text, props.name).replace(/\r\n?/g, "\n").replace(/\n$/, "").split("\n");
  return (
    <div data-testid="template-code" className="min-h-0 flex-1 overflow-auto bg-background py-1.5 font-mono text-[11px] leading-[1.6]">
      {lines.map((line, i) => (
        <div
          key={i}
          data-mark={props.marked?.has(i + 1) ? "" : undefined}
          data-added={props.added?.has(i + 1) ? "" : undefined}
          className={
            "grid grid-cols-[40px_1fr] whitespace-pre" +
            (props.marked?.has(i + 1) ? " bg-warning-soft shadow-[inset_3px_0_0_var(--warning)]" : props.added?.has(i + 1) ? " bg-success-soft" : "")
          }
        >
          <span className="pr-3 text-right text-(--code-gutter) select-none">
            {i + 1}
            {props.added?.has(i + 1) && <span className="text-success"> +</span>}
          </span>
          <span className="pr-3">
            {highlightLine(line).map((t, j) => (
              <span key={j} className={tokenClass[t.kind]}>
                <Named text={t.text} />
              </span>
            ))}
            {line === "" && " "}
          </span>
        </div>
      ))}
    </div>
  );
}
