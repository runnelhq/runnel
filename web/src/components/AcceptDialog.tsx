import { useEffect, useRef, useState, type ReactNode } from "react";
import { lineDiff } from "../extract";
import { Tab, YamlLine } from "./ExtractDialog";
import type { AcceptState } from "./fileview/useTestFile";
import { CheckIcon, FlaskIcon, InfoIcon } from "./Icons";
import { useReturnFocus } from "./returnFocus";

const fileName = (p: string) => p.slice(p.lastIndexOf("/") + 1);

/** Names in bold, joined with commas and "and". */
function names(list: string[]): ReactNode {
  return list.map((n, i) => (
    <span key={n}>
      {i > 0 && (i === list.length - 1 ? " and " : ", ")}
      <b className="font-mono">{n}</b>
    </span>
  ));
}

/**
 * "Accept actual" of a failed test (mockup E46a, state accept): the change of each file
 * runnel test --update would write, before anything is written; afterwards the test can
 * run again.
 */
export function AcceptDialog(props: { state: AcceptState; workflow: boolean; onCancel: () => void; onAccept: (again: boolean) => void }) {
  useReturnFocus();
  const { state } = props;
  const [shown, setShown] = useState(0);
  const [again, setAgain] = useState(true);
  const file = state.files[Math.min(shown, state.files.length - 1)];
  const transforms = state.files.flatMap((f) => f.transforms ?? []);
  const outputs = state.files.flatMap((f) => f.outputs ?? []);
  const what = props.workflow ? "outputs" : "records";
  const canAccept = state.files.length > 0 && !state.loading && !state.writing;
  // Escape cancels, as in the other dialogs.
  const cancel = useRef(props.onCancel);
  cancel.current = props.onCancel;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && !e.defaultPrevented && cancel.current();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  return (
    <div className="fixed inset-0 z-50 grid place-items-center bg-tiefe-950/45" onMouseDown={(e) => e.target === e.currentTarget && props.onCancel()}>
      <div
        role="dialog"
        aria-modal="true"
        aria-label={`Accept actual ${what}`}
        className="flex max-h-[min(720px,calc(100vh-32px))] w-190 max-w-[calc(100vw-32px)] flex-col rounded-xl border border-border bg-popover text-popover-foreground shadow-lg"
      >
        <div className="px-5 pt-4 pb-3">
          <h2 className="m-0 flex items-center gap-2.5 text-md font-semibold">
            <CheckIcon width={18} height={18} />
            Accept actual {what}
          </h2>
          <p className="m-0 mt-1.5 text-xs text-muted-foreground">
            {transforms.length > 0 ? (
              <>The records that reached {names(transforms)} become the expected ones</>
            ) : outputs.length > 0 ? (
              <>The actual values of {names(outputs)} become the expected ones</>
            ) : (
              <>The actual {what} become the expected ones</>
            )}
            , as with <span className="font-mono">runnel test --update</span>. Comments and the other lines of the file stay.
          </p>
        </div>
        {state.loading && <p className="m-0 border-t border-border px-5 py-3 text-xs text-muted-foreground">Running the test…</p>}
        {state.files.length > 0 && file && (
          <div className="flex min-h-0 flex-col border-t border-border">
            <div role="tablist" className="flex h-8 flex-none items-center gap-0.5 border-b border-border px-2">
              {state.files.map((f, i) => (
                <Tab key={f.path} active={f === file} onClick={() => setShown(i)}>
                  <FlaskIcon width={13} height={13} />
                  {fileName(f.path)}
                  <span className="text-[10px] text-muted-foreground">
                    {f.transforms?.length ? `records under ${f.transforms.map((t) => "expect." + t).join(", ")}` : f.outputs?.length ? "expect.outputs" : f.path}
                  </span>
                </Tab>
              ))}
            </div>
            <div data-testid="accept-preview" className="max-h-80 min-h-0 overflow-auto py-1.5 font-mono text-[11px] leading-relaxed">
              {lineDiff(file.before, file.content).map((l, i) => (
                <YamlLine key={i} line={l} />
              ))}
            </div>
          </div>
        )}
        {(state.notAccepted || state.error) && (
          <div className={"flex items-start gap-1.5 border-t border-border px-5 py-2.5 text-xs " + (state.error ? "text-destructive" : "text-muted-foreground")}>
            {state.error ? <span aria-hidden="true">✖</span> : <InfoIcon width={13} height={13} className="mt-px shrink-0" />}
            <span data-testid="accept-note">{state.error ?? state.notAccepted}</span>
          </div>
        )}
        {state.files.length > 0 && (
          <label className="flex cursor-pointer items-start gap-2 border-t border-border px-5 py-2.5 text-xs">
            <input type="checkbox" checked={again} onChange={(e) => setAgain(e.target.checked)} className="mt-0.5 accent-primary" />
            <span>
              Run the test again afterwards
              <small className="block text-2xs text-muted-foreground">It should pass; differences that cannot be written (e.g. a different status) stay.</small>
            </span>
          </label>
        )}
        <div className="flex items-center gap-2 border-t border-border px-5 py-3">
          <small className="text-muted-foreground">
            {state.files.length > 0 ? `Changes ${state.files.length === 1 ? "1 file" : `${state.files.length} files`}. The open tab has no unsaved changes.` : ""}
          </small>
          <span className="flex-1" />
          <button
            type="button"
            onClick={props.onCancel}
            className="inline-flex h-7 cursor-pointer items-center rounded-md border border-input bg-background px-2.5 text-xs font-medium hover:bg-muted"
          >
            {state.files.length > 0 || state.loading ? "Cancel" : "Close"}
          </button>
          {state.files.length > 0 && (
            <button
              type="button"
              disabled={!canAccept}
              onClick={() => props.onAccept(again)}
              className="inline-flex h-7 cursor-pointer items-center rounded-md border border-primary bg-primary px-2.5 text-xs font-medium text-primary-foreground disabled:cursor-default disabled:opacity-50"
            >
              Accept
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
