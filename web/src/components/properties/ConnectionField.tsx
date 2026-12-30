import { useMemo, useState } from "react";
import { useConnectionTypes, type Schema } from "../../catalog";
import {
  connectionPerEnvironment,
  connectionVariables,
  isDynamic,
  shownPerEnvironment,
  withoutStep,
  type ConnectionScope,
  type EnvironmentConnection,
} from "../../connectionValue";
import type { ExprContext } from "../../expressions";
import { blockFile, folderHint, folderOf, useProjectFiles } from "../../files";
import { requestHelp } from "../../help";
import { openFile, useConnections, useVariables } from "../../reference";
import type { Problem } from "../../workflow";
import { HelpIcon } from "../Icons";
import { IconButton, TextButton } from "../ui/Button";
import { Select } from "../ui/Select";
import { tip } from "../ui/Tooltip";
import { Field } from "./controls";
import { ExpressionField } from "./ExpressionField";

/** The entry of the list that turns the field into a text field. */
const textEntry = ":text";

/**
 * The connection of a step (ADR 0022, mockup e57b-connection-variable): a choice of the
 * connections of the project whose type the step accepts and of the variables that name
 * one per environment; below, what a variable is in each environment. Other values with
 * ${…} or {{ … }} are text. A fixed name that does not fit stays selectable and is marked.
 */
export function ConnectionField(props: {
  label: string;
  fieldKey: string;
  required?: boolean;
  schema: Schema;
  problems: Problem[];
  value: string;
  ctx: ExprContext;
  owner: string;
  onChange: (value: string | null) => void;
}) {
  const { value, ctx, problems } = props;
  const files = useProjectFiles();
  const messages = problems.map((p) => p.message).join("\n");
  // Again when files of the project change, e.g. a new connection, or the check says something else.
  const again = useMemo(() => ({ files, value, messages }), [files, value, messages]);
  const all = useConnections(files);
  const variables = useVariables(again);
  const connectionTypes = useConnectionTypes();
  const types = useMemo(() => props.schema["x-runnel-connection"] ?? [], [props.schema]);
  const params = ctx.params;
  const scope = useMemo<ConnectionScope | null>(
    () =>
      variables && all
        ? { variables, connections: all, types, params: params.map((p) => p.name), environmentFile: (name) => blockFile("environment", name, files) }
        : null,
    [variables, all, types, params, files],
  );
  const rows = useMemo(() => scope && connectionPerEnvironment(value, scope), [scope, value]);
  const offered = useMemo(() => (scope ? connectionVariables(scope) : []), [scope]);

  // The way the user chose with "Variable or expression…" (with the value of that moment) or "Choose from list".
  const [mode, setMode] = useState<{ as: "text"; from: string } | { as: "list" } | null>(null);
  const dynamic = isDynamic(value);
  const single = rows !== null && /^\$\{\w+\}$/.test(value);
  const asText = mode ? mode.as === "text" : dynamic && !single;

  const fitting = (all ?? []).filter((c) => types.length === 0 || types.includes(c.type));
  const other = (all ?? []).find((c) => c.name === value);
  const known = fitting.some((c) => c.name === value) || offered.some((v) => v.value === value);
  const helpType = rows?.find((r) => r.type)?.type ?? other?.type ?? types[0];
  const helpLabel = (helpType && connectionTypes.get(helpType)?.label) || helpType;
  const help = all && fitting.length === 0 ? `No connection of type ${types.join(" or ")} in the project yet` : props.schema.description;

  // Warnings leave the other environments working: at their line, or below the field.
  const atRows = (p: Problem) => rows !== null && p.severity === "warning" && shownPerEnvironment(p.message);
  const errors = problems.filter((p) => p.severity === "error");
  const warnings = problems.filter((p) => p.severity === "warning" && !atRows(p));
  const warned = warnings.length > 0 || rows?.some((r) => r.problem);
  // After "Variable or expression…" the text field starts empty; the file keeps its value until something is typed.
  const text = mode?.as === "text" && mode.from === value && !dynamic ? "" : value;
  const commit = (v: string) => props.onChange(v === "" ? null : v);

  const field = {
    label: props.label,
    fieldKey: props.fieldKey,
    required: props.required,
    help: warnings.length > 0 ? undefined : help,
    problems: errors,
    labelEnd: helpType && (
      <IconButton size={16} label={`Help for ${helpLabel}`} onClick={() => requestHelp(helpType, "connection", true)} className="self-center">
        <HelpIcon width={13} height={13} />
      </IconButton>
    ),
  };
  const below = (
    <>
      {rows && <PerEnvironment rows={rows} />}
      {warnings.map((w) => (
        <div key={w.message} className="mt-1 text-2xs text-foreground">
          <span className="text-warning">⚠</span> {withoutStep(w.message)}
        </div>
      ))}
    </>
  );

  if (asText) {
    return (
      <ExpressionField
        {...field}
        value={text}
        placeholder="${NAME} or {{ … }}"
        ctx={ctx}
        owner={props.owner}
        field={{ action: props.owner, key: props.fieldKey }}
        autoFocus={mode?.as === "text"}
        onCommit={commit}
        below={
          <>
            {below}
            <TextButton onClick={() => setMode({ as: "list" })} className="mt-1 block text-2xs">
              Choose from list
            </TextButton>
          </>
        }
      />
    );
  }
  return (
    <Field {...field}>
      {(p) => (
        <>
          <Select
            id={p.id}
            labelledBy={p.labelId}
            invalid={p.invalid}
            value={value}
            options={[
              { value: "", label: "Not set" },
              ...fitting.map((c) => ({ value: c.name, label: c.name, hint: connectionHint(c, types.length > 1), group: "Connections" })),
              ...(value !== "" && !dynamic && !known
                ? [{ value, label: other ? `${value} (type ${other.type} does not fit)` : `${value} (not found)`, group: "Connections" }]
                : []),
              ...offered.map((v) => ({ value: v.value, label: v.value, hint: v.types.join(", "), group: "Per environment" })),
              ...(dynamic && !known ? [{ value, label: value, group: "Per environment" }] : []),
              ...(offered.length === 0 && !dynamic ? [{ value: ":none", label: "No variable names a connection yet", group: "Per environment", disabled: true }] : []),
              { value: textEntry, label: "Variable or expression…" },
            ]}
            onChange={(v) => {
              if (v === textEntry) return setMode({ as: "text", from: value });
              setMode(null);
              commit(v);
            }}
            className={warned && !p.invalid ? "border-warning!" : ""}
          />
          {below}
        </>
      )}
    </Field>
  );
}

/** The folder of a connection, with its type where several fit. */
export const connectionHint = (c: { file: string; type: string }, type: boolean) => [folderHint(folderOf(c.file)), type && c.type].filter(Boolean).join(" · ") || undefined;

/** One line per environment with its connection and type; a click opens the place that decides it. */
function PerEnvironment(props: { rows: EnvironmentConnection[] }) {
  return (
    <ul aria-label="Connection per environment" className="m-0 mt-1.5 list-none overflow-hidden rounded-md border border-border p-0 text-2xs">
      {props.rows.map((r) => (
        <li key={r.environment} className="border-border not-first:border-t">
          {/* oxlint-disable-next-line runnel/raw-control -- row of the list of environments */}
          <button
            type="button"
            disabled={!r.file}
            {...tip(r.file && `Open ${r.file}`)}
            onClick={() => openFile(r.file!, r.line)}
            className="grid w-full cursor-pointer grid-cols-[3.5rem_1fr_auto] items-center gap-x-2 border-0 bg-transparent px-2 py-1 text-left text-foreground hover:bg-accent disabled:cursor-default"
          >
            <span className="truncate text-muted-foreground">{r.environment}</span>
            <span className="truncate font-mono">{r.name || "–"}</span>
            <span className="font-mono text-2xs text-muted-foreground">{r.type}</span>
            {r.problem && (
              <span className="col-span-2 col-start-2">
                <span className="text-warning">⚠</span> {r.problem}
              </span>
            )}
          </button>
        </li>
      ))}
    </ul>
  );
}
