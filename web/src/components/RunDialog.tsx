import { useState } from "react";
import { blockFile, folderOf } from "../files";
import type { ProjectInfo } from "../api";
import type { RunSettings, RunState } from "../run";
import type { Parameter } from "../workflow";
import { Dialog } from "./Dialog";
import { PlayIcon } from "./Icons";
import { RunStateChoice } from "./RunStateChoice";
import { FieldLabel, TextField } from "./ui/fields";
import { Select } from "./ui/Select";

/**
 * Environment and parameters of a run (mockup E8, state "run") and, if the file uses the state of the
 * project, what the run does with it (mockup S104c1). The values are
 * remembered per workflow; empty parameters use their default value.
 */
export function RunDialog(props: {
  path: string;
  project: ProjectInfo | null;
  parameters: Parameter[];
  usesState: boolean;
  initial: RunSettings | null;
  onRun: (settings: RunSettings) => void;
  onCancel: () => void;
}) {
  const envs = props.project?.environments ?? [];
  const def = props.project?.defaultEnvironment ?? "";
  const [environment, setEnvironment] = useState(() => {
    const e = props.initial?.environment ?? "";
    return e === "" || envs.includes(e) ? e : "";
  });
  const [params, setParams] = useState<Record<string, string>>(() =>
    Object.fromEntries(props.parameters.map((p) => [p.name, props.initial?.params[p.name] ?? ""])),
  );
  const [state, setState] = useState<RunState>(props.initial?.state ?? "read");
  const missing = props.parameters.filter((p) => p.required && !p.default && (params[p.name] ?? "") === "");
  const run = () => missing.length === 0 && props.onRun({ environment, params, state });
  const name = props.path.slice(props.path.lastIndexOf("/") + 1);

  return (
    <Dialog
      form
      title={`Run ${name}`}
      icon={<PlayIcon width={14} height={14} />}
      iconClass="bg-success-soft text-status-success"
      onCancel={props.onCancel}
      actions={[
        { label: "Cancel", onClick: props.onCancel },
        {
          label: "Run",
          icon: <PlayIcon width={14} height={14} />,
          tone: "primary",
          disabled: missing.length > 0,
          onClick: run,
        },
      ]}
    >
      <form
        onSubmit={(e) => {
          e.preventDefault();
          run();
        }}
      >
        <p>
          Runs the saved file. The values are remembered for this file; <b>Run</b> uses them until you change them
          here.
        </p>
        <FieldLabel id="run-env-label" htmlFor="run-env" fieldKey="environment">
          Environment
        </FieldLabel>
        {envs.length > 0 ? (
          <Select
            id="run-env"
            labelledBy="run-env-label"
            value={environment}
            options={[
              ...(def === "" ? [{ value: "", label: "No environment" }] : []),
              ...envs.map((e) => ({ value: e === def ? "" : e, label: e === def ? `${e} (default)` : e, hint: `${folderOf(blockFile("environment", e))}/` })),
            ]}
            onChange={setEnvironment}
          />
        ) : (
          <p className="mt-0 text-xs">The project has no environments.</p>
        )}
        {envs.length > 0 && (
          <div className="mt-1 text-2xs">Variables of {environment || def ? blockFile("environment", environment || def) : "the environment"}</div>
        )}
        {props.usesState && <RunStateChoice value={state} environment={environment || def} onChange={setState} />}
        {props.parameters.length > 0 && <h3 className="mt-4 mb-2 text-xs font-semibold text-foreground">Parameters</h3>}
        {props.parameters.map((p) => {
          const id = `run-param-${p.name}`;
          const isMissing = missing.includes(p);
          return (
            <div key={p.name} className="mb-3">
              <FieldLabel id={`${id}-label`} htmlFor={id} required={p.required} fieldKey={p.type ?? "string"}>
                <span className="font-mono">{p.name}</span>
              </FieldLabel>
              {p.enum && p.enum.length > 0 ? (
                <Select
                  id={id}
                  labelledBy={`${id}-label`}
                  value={params[p.name] ?? ""}
                  invalid={isMissing}
                  options={[{ value: "", label: p.default ? `${p.default} (default)` : "Choose…" }, ...p.enum.map((v) => ({ value: v, label: v }))]}
                  onChange={(v) => setParams({ ...params, [p.name]: v })}
                />
              ) : (
                <TextField
                  id={id}
                  code
                  invalid={isMissing}
                  value={params[p.name] ?? ""}
                  placeholder={p.default ? `${p.default} (default)` : undefined}
                  onChange={(e) => setParams({ ...params, [p.name]: e.target.value })}
                />
              )}
              <div className={"mt-1 text-2xs" + (isMissing ? " text-status-failed" : "")}>
                {isMissing ? "✖ Required" : p.description ?? (p.default && params[p.name] ? `Default: ${p.default}` : "")}
              </div>
            </div>
          );
        })}
        <button type="submit" hidden />
      </form>
    </Dialog>
  );
}
