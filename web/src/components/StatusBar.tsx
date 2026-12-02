import { useEffect, useRef, useState } from "react";
import type { Connection } from "../api";
import { formatDuration, type RunView } from "../run";
import { InfoIcon } from "./Icons";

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
}) {
  const s = states[props.connection];
  return (
    <footer className="flex items-center gap-4 border-t border-border bg-muted px-3 text-xs text-muted-foreground">
      <span className={s.className} data-testid="connection">
        {s.symbol} {s.text}
      </span>
      <span className="font-mono text-2xs">{window.location.host}</span>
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
      {props.notReopened && props.notReopened.length > 0 && <ReopenNote paths={props.notReopened} onDismiss={() => props.onDismissNote?.()} />}
      <span className="flex-1" />
      {props.version && <span>Runnel {props.version}</span>}
    </footer>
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
