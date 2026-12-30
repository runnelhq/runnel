import { useState } from "react";
import type { PreviewRecords, PreviewResult } from "../preview";
import type { Link } from "../workflow";
import { ReloadIcon } from "./Icons";
import { errorFields } from "../rules";
import { Button } from "./ui/Button";
import { Empty } from "./ui/Empty";
import { Select } from "./ui/Select";
import { num, td, th, trHover } from "./ui/table";
import { tip } from "./ui/Tooltip";
import { Views } from "./ui/Views";

/** What the preview shows: the output of the previewed transform or the records of a link (by index). */
export type PreviewSelection = "output" | number;

const numericTypes = new Set(["int", "decimal", "float"]);
const viewKey = "runnel.preview.view";

/**
 * The tab "Preview" below the canvas (mockup design/mockups/s44-preview.html): the records
 * of the previewed transform or of a link as a table or as JSON, the number of records
 * per input, and Refresh.
 */
export function PreviewPanel(props: {
  upTo: string;
  result: PreviewResult | null;
  loading: boolean;
  /** A problem before the preview ran (e.g. an error in the file). */
  error: string | null;
  links: Link[];
  selected: PreviewSelection;
  onSelect: (s: PreviewSelection) => void;
  limit: number;
  onLimit: (limit: number) => void;
  onRefresh: () => void;
}) {
  const { result, upTo, selected } = props;
  const [view, setView] = useState<"table" | "json">(() => {
    try {
      return localStorage.getItem(viewKey) === "json" ? "json" : "table";
    } catch {
      return "table";
    }
  });
  const choose = (v: "table" | "json") => {
    setView(v);
    try {
      localStorage.setItem(viewKey, v);
    } catch {
      // only a convenience
    }
  };
  const label = (s: PreviewSelection) => {
    if (s === "output") return `${upTo} (output)`;
    const l = props.links[s];
    return l ? `${l.from} → ${l.to}${l.type === "error" ? " (error link)" : ""}` : `link ${s + 1}`;
  };
  const choices: PreviewSelection[] = ["output", ...Object.keys(result?.links ?? {}).map(Number).sort((a, b) => a - b)];
  const shown: PreviewRecords | undefined = result ? (selected === "output" ? result.output : result.links[selected]) : undefined;
  const failed = props.error ?? (result && result.status !== "succeeded" ? (result.error ?? "the preview did not finish") : null);

  return (
    <div data-testid="preview" className="flex min-h-0 flex-1 flex-col">
      <div className="flex h-10 shrink-0 items-center gap-2.5 border-t border-border px-3 text-xs whitespace-nowrap text-muted-foreground">
        <Select
          label="Records of"
          className="w-auto! max-w-90"
          value={String(selected)}
          options={choices.map((c) => ({ value: String(c), label: label(c) }))}
          onChange={(v) => props.onSelect(v === "output" ? "output" : Number(v))}
        />
        {shown && (
          <span data-testid="preview-count">
            <b className="font-medium text-foreground">{shown.rows}</b> {shown.rows === 1 ? "record" : "records"}
            {shown.records.length < shown.rows ? ` (first ${shown.records.length} shown)` : ""}
          </span>
        )}
        {props.loading && <span>Running the preview…</span>}
        <span className="flex-1" />
        <span className="inline-flex items-center gap-1.5">
          First
          <Select
            label="Records per input"
            className="w-auto!"
            value={String(props.limit)}
            options={[100, 1000].map((n) => ({ value: String(n), label: String(n) }))}
            onChange={(v) => props.onLimit(Number(v))}
          />
          per input
        </span>
        <Views
          label="Show as"
          value={view}
          options={[
            { value: "table", label: "Table" },
            { value: "json", label: "JSON" },
          ]}
          onChange={choose}
        />
        <Button icon={<ReloadIcon width={14} height={14} />} tooltip="Run the preview again (also after changes)" onClick={props.onRefresh}>
          Refresh
        </Button>
      </div>
      {failed && (
        <div role="alert" className="mx-3 my-2.5 grid grid-cols-[18px_1fr] gap-2 rounded-md bg-danger-soft px-3 py-2.5 text-xs text-status-failed">
          <span>✖</span>
          <div>
            <b>{result?.failedAt ? `The preview stopped at ${result.failedAt}` : "The preview did not run"}</b>
            <p className="mt-1 mb-0 text-foreground">{failed}</p>
          </div>
        </div>
      )}
      {!failed && shown && (view === "table" ? <RecordTable records={shown} /> : <RecordJSON records={shown} />)}
    </div>
  );
}

function cellText(v: unknown): string {
  if (v === null || v === undefined) return "null";
  if (typeof v === "object") return JSON.stringify(v);
  return String(v);
}

function RecordTable(props: { records: PreviewRecords }) {
  const { fields, records } = props.records;
  if (records.length === 0) return <Empty title="No records" />;
  const cell = td + " max-w-70 truncate border-r font-mono text-2xs whitespace-nowrap";
  return (
    <div className="min-h-0 flex-1 overflow-auto border-t border-border text-xs">
      <table role="table" aria-label="Records" className="min-w-full border-collapse">
        <thead>
          <tr>
            <th className={th() + " w-11 border-r text-right!"}>#</th>
            {fields.map((f) => (
              <th key={f.name} className={th(true) + " border-r" + (errorFields.has(f.name) ? "" : " text-foreground!") + (numericTypes.has(f.type) ? " text-right!" : "")}>
                {f.name}
                <span className="ml-1 font-mono font-normal text-muted-foreground">{f.type || "null"}</span>
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {records.map((row, i) => (
            <tr key={i} className={trHover}>
              <td className={cell + " text-right text-muted-foreground tabular-nums"}>{i + 1}</td>
              {fields.map((f, j) => {
                const v = row[j];
                const meta = errorFields.has(f.name);
                const cls =
                  v === null || v === undefined
                    ? " font-sans text-muted-foreground italic"
                    : numericTypes.has(f.type)
                      ? " " + num
                      : meta
                        ? f.name === "_error"
                          ? " text-status-failed"
                          : " text-muted-foreground"
                        : "";
                return (
                  <td key={f.name} {...tip(cellText(v))} className={cell + cls}>
                    {cellText(v)}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function RecordJSON(props: { records: PreviewRecords }) {
  const { fields, records } = props.records;
  const objects = records.map((row) => Object.fromEntries(fields.map((f, j) => [f.name, row[j] ?? null])));
  return (
    <pre data-testid="preview-json" className="m-0 min-h-0 flex-1 overflow-auto border-t border-border px-3 py-2 font-mono text-2xs leading-relaxed text-foreground">
      {JSON.stringify(objects, null, 2)}
    </pre>
  );
}
