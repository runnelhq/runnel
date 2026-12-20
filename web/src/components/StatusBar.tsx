import { useEffect, useRef, useState, type ReactNode } from "react";
import type { Connection } from "../api";
import { useTriggers } from "../forms";
import { formatDuration, type RunView } from "../run";
import { InfoIcon, MaximizeIcon, PauseIcon } from "./Icons";
import { keyHint } from "../shortcuts";

const states: Record<Connection, { symbol: string; text: string; className: string }> = {
  connecting: { symbol: "…", text: "Connecting", className: "text-muted-foreground" },
  connected: { symbol: "●", text: "Connected", className: "text-success" },
  disconnected: { symbol: "⚠", text: "Disconnected", className: "text-warning" },
};

export function StatusBar(props: {
  connection: Connection;
  version: string | null;
  summary: string | null;
  dirty?: boolean;
  /** The current or last run of the open workflow (mockup E8). */
  run?: RunView | null;
  /** A tab is being dragged (mockup E35): how to drop or cancel instead of the file. */
  dragging?: boolean;
  /** Remembered tabs whose files no longer exist (mockup E35), until dismissed. */
  notReopened?: string[] | null;
  onDismissNote?: () => void;
  /** The canvas is maximized (mockup E30): a note that restores the panels on a click. */
  onRestore?: (() => void) | null;
}) {
  const s = states[props.connection];
  return (
    <footer className="flex items-center gap-4 border-t border-border bg-muted px-3 text-xs text-muted-foreground">
      <span className={s.className} data-testid="connection">
        {s.symbol} {s.text}
      </span>
      <span className="font-mono text-2xs">{window.location.host}</span>
      <TriggersOff />
      {props.dragging ? (
        <span data-testid="drag-hint">
          Drop to move the tab ·{" "}
          <kbd className="rounded-[3px] border border-border bg-background px-1 font-mono text-[10px] text-foreground">Esc</kbd> cancels
        </span>
      ) : (
        <>
          {props.summary && <span data-testid="file-summary">{props.summary}</span>}
          {props.run && <RunStatus run={props.run} />}
          {props.dirty && (
            <span className="text-foreground" data-testid="unsaved">
              ● Unsaved changes
            </span>
          )}
        </>
      )}
      {props.onRestore && (
        <button
          type="button"
          data-testid="maximized-note"
          title="Show the panels again as they were"
          onClick={props.onRestore}
          className="inline-flex h-4.5 cursor-pointer items-center gap-1.5 rounded-full border border-border bg-accent px-2 font-[inherit] text-2xs text-accent-foreground"
        >
          <MaximizeIcon width={12} height={12} />
          Maximized · <kbd className="font-mono text-[10px]">{keyHint("maximize")}</kbd> to restore
        </button>
      )}
      {props.notReopened && props.notReopened.length > 0 && <ReopenNote paths={props.notReopened} onDismiss={() => props.onDismissNote?.()} />}
      <span className="flex-1" />
      {/* Quick open and the search in the project (mockup E28). */}
      <span className="whitespace-nowrap">
        Go to file <Key>{keyHint("quickOpen")}</Key>
      </span>
      <span className="whitespace-nowrap">
        Search <Key>{keyHint("searchProject")}</Key>
      </span>
      {props.version && <span>Runnel {props.version}</span>}
    </footer>
  );
}

const explainEvent = "runnel:explain-triggers-off";

/** explainTriggersOff opens the explanation at the chip "Triggers off" (the link "Why?" of the trigger form). */
export function explainTriggersOff() {
  window.dispatchEvent(new Event(explainEvent));
}

const chipClass =
  "inline-flex h-4.5 items-center gap-1.25 rounded-full border border-border bg-background px-1.75 text-2xs font-medium text-foreground [&_svg]:stroke-[2.6]";

/** The chip "Triggers off" (mockup E37): this server loads the triggers but starts no runs (runnel serve --no-triggers). */
function TriggersOff() {
  const off = useTriggers()?.off;
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    const show = () => setOpen(true);
    window.addEventListener(explainEvent, show);
    return () => window.removeEventListener(explainEvent, show);
  }, []);
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    const onDown = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setOpen(false);
    window.addEventListener("keydown", onKey);
    window.addEventListener("mousedown", onDown);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("mousedown", onDown);
    };
  }, [open]);
  if (!off) return null;
  return (
    <span ref={box} className="relative">
      <button
        type="button"
        data-testid="triggers-off"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
        className={`${chipClass} cursor-pointer ${open ? "border-ring outline-2 outline-ring/20" : ""}`}
      >
        <PauseIcon width={9} height={9} />
        Triggers off
      </button>
      {open && (
        <div
          role="dialog"
          aria-label="Triggers are off"
          className="absolute bottom-7 -left-12 z-20 w-105 rounded-lg border border-border bg-popover px-4 py-3.5 text-xs text-popover-foreground shadow-lg"
        >
          <h4 className="m-0 mb-1.5 flex items-center gap-2 text-sm font-semibold">
            <span className={chipClass}>
              <PauseIcon width={9} height={9} />
              Triggers off
            </span>
            Triggers are off in this editor
          </h4>
          <p className="m-0 mb-2 text-muted-foreground">
            This editor was started with <span className="font-mono">runnel serve --no-triggers</span>, usually next to the Windows service, which runs the triggers.
          </p>
          <ul className="m-0 mb-2.5 list-disc pl-4 text-muted-foreground [&_b]:font-semibold [&_b]:text-foreground [&_li]:mb-0.75">
            <li>
              Triggers are shown and can be edited; <b>saved changes</b> reach the service without a restart.
            </li>
            <li>
              They start <b>no runs here</b>, and HTTP triggers get no listener.
            </li>
            <li>
              <b>Run</b> of a trigger and runs from the canvas run here, with your Windows account and your secrets, and stay in your run history.
            </li>
          </ul>
          <p className="m-0 text-2xs text-muted-foreground">
            To run the triggers here instead, restart without <span className="font-mono">--no-triggers</span>.
          </p>
          <span aria-hidden="true" className="absolute -bottom-1.25 left-20 size-2.5 rotate-45 border-r border-b border-border bg-popover" />
        </div>
      )}
    </span>
  );
}

const runText: Record<string, { symbol: string; text: string; className: string }> = {
  running: { symbol: "●", text: "Running", className: "text-status-running" },
  succeeded: { symbol: "✔", text: "Last run succeeded", className: "text-status-success" },
  failed: { symbol: "✖", text: "Last run failed", className: "text-status-failed" },
  cancelled: { symbol: "■", text: "Last run cancelled", className: "" },
};

/** "● Running (dev) · 1.4 s" or "✔ Last run succeeded · 2.0 s". */
function RunStatus({ run }: { run: RunView }) {
  const [now, setNow] = useState(() => Date.now());
  const running = run.status === "running";
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => setNow(Date.now()), 200);
    return () => clearInterval(t);
  }, [running]);
  // A run of the run history on the canvas (S26e2): "Showing run 01M… · failed".
  const t = run.history && !running ? { ...runText[run.status], text: `Showing run ${run.id.slice(0, 12)} · ${run.status}` } : runText[run.status];
  const ms = run.durationMs ?? (running ? Math.max(0, now - run.started) : undefined);
  return (
    <span data-testid="run-status" className={t.className} title={run.error}>
      {t.symbol} {t.text}
      {running && run.environment ? ` (${run.environment})` : ""}
      {ms !== undefined ? ` · ${formatDuration(ms)}` : ""}
    </span>
  );
}

/** "1 tab could not be reopened: file no longer exists": neutral, once, gone with × or after 10 s. */
function ReopenNote(props: { paths: string[]; onDismiss: () => void }) {
  const dismiss = useRef(props.onDismiss);
  dismiss.current = props.onDismiss;
  useEffect(() => {
    const t = setTimeout(() => dismiss.current(), 10_000);
    return () => clearTimeout(t);
  }, []);
  const n = props.paths.length;
  return (
    <span aria-live="polite" data-testid="reopen-note" title={`Not reopened: ${props.paths.join(", ")}`} className="inline-flex items-center gap-1.5 text-foreground">
      <InfoIcon width={13} height={13} className="text-muted-foreground" />
      {n === 1 ? "1 tab could not be reopened: file no longer exists" : `${n} tabs could not be reopened: files no longer exist`}
      <button type="button" aria-label="Dismiss" title="Dismiss" onClick={props.onDismiss} className="cursor-pointer border-0 bg-transparent px-0.5 text-muted-foreground hover:text-foreground">
        ×
      </button>
    </span>
  );
}

function Key(props: { children: ReactNode }) {
  return <kbd className="rounded-[3px] border border-border bg-background px-1 font-mono text-[10px] text-foreground">{props.children}</kbd>;
}
