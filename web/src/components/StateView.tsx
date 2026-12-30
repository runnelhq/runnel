import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { APIError } from "../request";
import { fetchRun, timeOf } from "../runs";
import { deleteStateValue, fetchState, fetchStateValue, filterState, saveStateValue, stateId, type StateValue } from "../state";
import { CloseButton } from "./CloseButton";
import { FilterSelect } from "./FilterSelect";
import { Button, TextButton } from "./ui/Button";
import { Empty } from "./ui/Empty";
import { SearchField, TextArea, TextField } from "./ui/fields";
import { GroupRow, HeadRow, Row } from "./ui/table";
import { rowTip, tip } from "./ui/Tooltip";
import { PencilIcon, WorkflowIcon } from "./Icons";

/** At most this many rows; the search finds the others. */
const maxRows = 500;

/** What was typed for a value, and the revision it was typed for. */
interface Draft {
  text: string;
  rev: number;
}

const envLabel = (environment: string) => environment || "Without environment";
const fileName = (path: string) => path.slice(path.lastIndexOf("/") + 1);
const updatedLabel = (iso: string) => `${new Date(iso).toLocaleDateString("en-GB", { day: "numeric", month: "short" })} ${timeOf(iso)}`;

/**
 * The values that workflows keep between runs (mockup S104c2): a list by environment and key, and a panel to change
 * or delete one. tick changes when a run starts or ends; a change by "runnel state" shows when the window gets the
 * focus again.
 */
export function StateView(props: { active: boolean; tick: number; switcher: ReactNode; onShowRun: (id: string) => void; onSummary: (text: string | null) => void }) {
  const { active, tick, onSummary } = props;
  const [values, setValues] = useState<StateValue[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [environment, setEnvironment] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState<{ environment: string; key: string } | null>(null);
  const [drafts, setDrafts] = useState<Record<string, Draft>>({});

  const asked = useRef(0);
  const reload = useCallback(async () => {
    const n = ++asked.current;
    try {
      const list = await fetchState();
      if (n !== asked.current) return;
      setValues(list);
      setError(null);
    } catch (err) {
      if (n === asked.current) setError(err instanceof Error ? err.message : String(err));
    }
  }, []);
  useEffect(() => {
    if (!active) return;
    void reload();
    const again = () => void reload();
    window.addEventListener("focus", again);
    return () => window.removeEventListener("focus", again);
  }, [active, tick, reload]);

  const count = values?.length;
  useEffect(() => {
    if (active && count !== undefined) onSummary(count === 1 ? "1 value" : `${count} values`);
  }, [active, count, onSummary]);

  const environments = useMemo(() => [...new Set((values ?? []).map((v) => v.environment))], [values]);
  const shown = useMemo(() => filterState(values ?? [], environment, query), [values, environment, query]);
  const id = selected && stateId(selected);
  const value = values?.find((v) => stateId(v) === id);
  const setDraft = (draft: Draft | null) =>
    setDrafts((all) => {
      const next = { ...all };
      delete next[id ?? ""];
      if (draft && id) next[id] = draft;
      return next;
    });

  return (
    <div className="grid min-h-0 min-w-0 flex-1 grid-cols-[minmax(0,1fr)_320px]" data-testid="state-view">
      <div className="flex min-h-0 min-w-0 flex-col">
        <div className="flex min-h-11 shrink-0 flex-wrap items-center gap-2 border-b border-border px-4 py-1.5" role="toolbar" aria-label="Filter">
          {props.switcher}
          <FilterSelect
            label="Environment"
            value={environment === null ? "" : `=${environment}`}
            options={environments.map((e) => [`=${e}`, e || "None"])}
            onChange={(v) => setEnvironment(v ? v.slice(1) : null)}
          />
          <SearchField label="Search keys" className="w-50" placeholder="Search keys" value={query} onChange={(e) => setQuery(e.target.value)} onKeyDown={(e) => e.key === "Escape" && setQuery("")} />
          <span className="flex-1" />
          <span className="inline-flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground" {...tip("Values that a run stores appear without reloading")}>
            <span className="size-1.75 rounded-full bg-success" />
            Live
          </span>
        </div>
        {error && (
          <div role="alert" className="flex gap-2 border-b border-border bg-danger-soft px-4 py-2 text-xs text-status-failed">
            <span>✖</span>
            <span className="min-w-0 break-words">Could not load the state: {error}</span>
          </div>
        )}
        {values?.length === 0 ? <NoValues /> : values && <List values={shown} selected={id} onSelect={setSelected} />}
      </div>
      <section aria-label="Value" className="flex min-h-0 flex-col border-l border-border bg-background">
        <div className="flex h-9 shrink-0 items-center border-b border-border px-4">
          <span className="label-caps">Value</span>
          <span className="flex-1" />
          {selected && <CloseButton size="panel" label="Close the value" tooltip="Close" onClick={() => setSelected(null)} />}
        </div>
        <div className="min-h-0 flex-1 overflow-auto p-4 text-xs">
          {value ? (
            <Details key={id} value={value} draft={drafts[id!]} onDraft={setDraft} onChanged={reload} onShowRun={props.onShowRun} />
          ) : (
            <p className="m-0 text-muted-foreground">
              {selected && values ? `${selected.key} was deleted.` : "Select a value to change or delete it."}
            </p>
          )}
        </div>
      </section>
    </div>
  );
}

const columns = "grid-cols-[minmax(100px,180px)_64px_minmax(100px,1fr)_104px_minmax(80px,190px)] gap-2.5 px-4 whitespace-nowrap";
const heads = ["Key", "Type", "Value", "Updated", "Set by"];

function List(props: { values: StateValue[]; selected: string | null; onSelect: (v: StateValue) => void }) {
  const rows = props.values.slice(0, maxRows);
  const n = props.values.length;
  return (
    <div className="min-h-0 flex-1 overflow-auto text-xs" role="table" aria-label="State">
      <HeadRow columns={columns} heads={heads} />
      {rows.map((v, i) => {
        const id = stateId(v);
        const selected = id === props.selected;
        return [
          (i === 0 || rows[i - 1].environment !== v.environment) && (
            <GroupRow key={`env:${v.environment}`}>{envLabel(v.environment)}</GroupRow>
          ),
          <Row key={id} columns={columns} selected={selected} onOpen={() => props.onSelect(v)}>
            <span role="cell" {...rowTip(v.key)} className="truncate font-mono text-2xs">
              {v.key}
            </span>
            <span role="cell" className="text-muted-foreground">
              {v.type}
            </span>
            <span role="cell" className="truncate font-mono text-2xs">
              {v.text}
              {v.truncated && "…"}
            </span>
            <span role="cell" className="font-mono text-2xs">
              {updatedLabel(v.updated)}
            </span>
            <span role="cell" {...rowTip(v.path)} className="inline-flex min-w-0 items-center gap-1.5">
              {v.path ? <WorkflowIcon width={14} height={14} className="shrink-0 text-muted-foreground" /> : <PencilIcon width={14} height={14} className="shrink-0 text-muted-foreground" />}
              <span className="truncate">{v.path ? fileName(v.path) : "by hand"}</span>
            </span>
          </Row>,
        ];
      })}
      <div className="flex min-h-10 items-center gap-3 px-4 text-muted-foreground">
        <span>{n === 0 ? "No key matches the filters" : n > maxRows ? `First ${maxRows} of ${n} values; search for a key to see the others` : n === 1 ? "1 value" : `${n} values`}</span>
        <span className="flex-1" />
        <span>Runs started in the editor store values only with State: Read and save</span>
      </div>
    </div>
  );
}


function Details(props: {
  value: StateValue;
  draft?: Draft;
  onDraft: (draft: Draft | null) => void;
  /** Loads the list again. */
  onChanged: () => Promise<void>;
  onShowRun: (id: string) => void;
}) {
  const { value, draft, onDraft } = props;
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const full = useFullText(value, setError);
  const text = draft?.text ?? full ?? "";
  // Another value than the one the draft was typed for.
  const changed = !!draft && draft.rev !== value.rev;

  const act = async (what: () => Promise<unknown>, done: () => void) => {
    setBusy(true);
    setError(null);
    try {
      await what();
      done();
    } catch (err) {
      // After a change in the meantime the list shows the new value; with a draft, a note says so.
      if (!(err instanceof APIError && err.status === 409 && !asking)) setError(err instanceof Error ? err.message : String(err));
    }
    await props.onChanged();
    setBusy(false);
  };
  const canSave = !!draft && !busy && full !== null;
  const save = () => canSave && void act(() => saveStateValue(value, text), () => onDraft(null));
  const showRun = async (id: string) => {
    try {
      await fetchRun(id);
      props.onShowRun(id);
    } catch (err) {
      setError(err instanceof APIError && err.status === 404 ? "The run is no longer in the run history." : String(err));
    }
  };

  const field = {
    "aria-label": "Value",
    value: text,
    disabled: full === null || busy,
    spellCheck: false,
    onChange: (e: { target: { value: string } }) => onDraft(e.target.value === full && !changed ? null : { text: e.target.value, rev: draft?.rev ?? value.rev }),
    code: true,
  };
  return (
    <div data-testid="state-details">
      <h2 className="m-0 mb-3 font-mono text-sm font-semibold break-all">{value.key}</h2>
      <dl className="m-0 mb-4 grid grid-cols-[88px_1fr] gap-x-2 gap-y-1.5 [&_dd]:m-0 [&_dd]:min-w-0 [&_dd]:break-words [&_dt]:text-muted-foreground">
        <dt>Environment</dt>
        <dd>{value.environment || "none"}</dd>
        <dt>Type</dt>
        <dd>{value.type}</dd>
        <dt>Updated</dt>
        <dd {...tip(value.updated)}>{updatedLabel(value.updated)}</dd>
        <dt>Set by</dt>
        <dd {...tip(value.path)}>
          {value.path ? fileName(value.path) : "by hand"}
          {value.runId && (
            <TextButton className="block text-xs" onClick={() => void showRun(value.runId!)}>
              Show the run
            </TextButton>
          )}
        </dd>
      </dl>
      {error && (
        <div role="alert" className="mb-3.5 rounded-md bg-danger-soft px-3 py-2.5 break-words text-status-failed">
          ✖ {error}
        </div>
      )}
      {asking ? (
        <>
          <div role="alertdialog" aria-label={`Delete ${value.key}?`} className="mb-3.5 rounded-md bg-danger-soft px-3 py-2.5">
            <b className="mb-0.5 block break-all text-status-failed">
              ✖ Delete {value.key}
              {value.environment && ` for ${value.environment}`}?
            </b>
            The next run starts with the default of its Get State step, as if no run had stored a value yet. This cannot be undone.
          </div>
          <div className="flex gap-2">
            <Button kind="danger" disabled={busy} onClick={() => void act(() => deleteStateValue(value), () => onDraft(null))}>
              Delete
            </Button>
            <Button autoFocus disabled={busy} onClick={() => (setAsking(false), setError(null))}>
              Cancel
            </Button>
          </div>
        </>
      ) : (
        <>
          {changed && (
            <div role="status" className="mb-3.5 rounded-md bg-warning-soft px-3 py-2.5">
              <b className="mb-0.5 block text-warning">⚠ Changed in the meantime</b>
              {value.runId ? "A run has stored" : "Set by hand to"} <span className="font-mono break-all">{value.text.length > 100 || value.truncated ? value.text.slice(0, 100) + "…" : value.text}</span> since you opened this value. Yours is not saved.
            </div>
          )}
          <div className="mb-1 font-medium">Value</div>
          {value.type === "string" || value.type === "json" ? (
            <TextArea {...field} rows={Math.min(16, Math.max(text.split("\n").length, Math.ceil(text.length / 36), 1))} />
          ) : (
            <TextField {...field} onKeyDown={(e) => e.key === "Enter" && save()} />
          )}
          <p className="mt-1.5 mb-3.5 text-2xs text-muted-foreground">
            {changed
              ? "Save again to replace the new value."
              : "The next run goes on from this value. A run that has already read it and sets it fails instead of replacing your change."}
          </p>
          <div className="flex gap-2">
            <Button kind="primary" disabled={!canSave} onClick={save}>
              {changed ? "Save again" : "Save"}
            </Button>
            <Button disabled={!draft || busy} onClick={() => (onDraft(null), setError(null))}>
              Discard
            </Button>
            <span className="flex-1" />
            {!changed && (
              <Button kind="danger" disabled={busy} onClick={() => (setAsking(true), setError(null))}>
                Delete…
              </Button>
            )}
          </div>
        </>
      )}
    </div>
  );
}

/** The whole text of a value, which the list may have shortened; null while it loads. */
function useFullText(value: StateValue, onError: (message: string) => void): string | null {
  const [loaded, setLoaded] = useState<StateValue | null>(null);
  const { environment, key, rev, truncated } = value;
  useEffect(() => {
    if (!truncated) return;
    let live = true;
    fetchStateValue({ environment, key }).then(
      (v) => live && setLoaded(v),
      (err: unknown) => live && onError(err instanceof Error ? err.message : String(err)),
    );
    return () => {
      live = false;
    };
  }, [environment, key, rev, truncated, onError]);
  if (!truncated) return value.text;
  return loaded?.rev === rev ? loaded.text : null;
}

function NoValues() {
  return (
    <>
      <div role="table" aria-label="State" className="text-xs">
        <HeadRow columns={columns} heads={heads} />
      </div>
      <Empty title="No values yet">
        <p className="m-0 mb-2">
          Workflows keep values from one run to the next with <span className="font-mono">core.set-state</span>, e.g. up to which point in time orders are loaded, and read them with{" "}
          <span className="font-mono">core.get-state</span>.
        </p>
        <p className="m-0">
          Runs started in the editor store them only with <b className="font-semibold text-foreground">State: Read and save</b> in the run dialog.
        </p>
      </Empty>
    </>
  );
}
