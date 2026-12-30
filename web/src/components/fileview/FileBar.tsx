import type { ReactNode } from "react";
import { keyHint } from "../../shortcuts";
import { fullPath, kindLabel, kindOf } from "../../files";
import { runTriggerTarget } from "../../forms";
import type { GraphKind, Validation } from "../../workflow";
import { ChevronIcon, LockIcon, PlayIcon, RedoIcon, SaveIcon, StopIcon, UndoIcon } from "../Icons";
import { CloseButton } from "../CloseButton";
import { Button, IconButton } from "../ui/Button";
import { Badge, CopyPath } from "./controls";
import type { Toast } from "./types";
import { tip } from "../ui/Tooltip";

const problemList = (v: Validation, severity: "error" | "warning") =>
  v.problems
    .filter((p) => p.severity === severity)
    .map((p) => (p.line ? `${p.line}:${p.column ?? 1} ${p.message}` : p.message))
    .join("\n");

/**
 * The file bar above a file, the same for every kind (mockup E48, after E7/E8): the name with the
 * path in its tooltip and "Copy path" as a symbol next to it, problem badges and "Checking…", then
 * the buttons of the file (children). The kind is in data-kind (the tab shows it with its icon).
 */
export function FileBar(props: {
  path: string;
  projectDir: string | null;
  editsText: boolean;
  validation: Validation | null;
  variableWarning?: { count: number; text: string } | null;
  /** Typed text waiting for the typing pause or a check on its way (YAML view). */
  checking: boolean;
  /** The badges open the list of problems below the canvas, also from the YAML view. */
  openProblems?: () => void;
  /** A composite action: the type workflows use it with, e.g. project.archive-day (mockup E44). */
  typeName?: string;
  /** Why a file the editor could change is read only, e.g. a composite action of a plugin (S129c). */
  readOnly?: string;
  children?: ReactNode;
}) {
  const { path, validation, openProblems } = props;
  return (
    <div className="flex h-10 shrink-0 items-center gap-3 border-b border-border px-4">
      <span className="font-mono text-xs whitespace-nowrap text-muted-foreground" data-testid="crumbs" data-kind={kindLabel[kindOf(path)]} {...tip(path)}>
        <b className="font-medium text-foreground">{path.slice(path.lastIndexOf("/") + 1)}</b>
      </span>
      <CopyPath path={props.projectDir ? fullPath(props.projectDir, path) : null} />
      {props.typeName && (
        <Badge testId="type-name" tooltip={props.readOnly ? "Type for workflows" : "Type for workflows of this project"}>
          <span className="font-mono">{props.typeName}</span>
        </Badge>
      )}
      {(!props.editsText || props.readOnly) && (
        <Badge testId="read-only" tooltip={props.readOnly ?? "This file can be changed in your text editor"}>
          <LockIcon width={12} height={12} />
          Read-only
        </Badge>
      )}
      {validation && validation.errors > 0 && (
        <Badge
          testId="error-count"
          tone="error"
          tooltip={problemList(validation, "error")}
          onClick={openProblems}
        >
          ✖ {validation.errors}
        </Badge>
      )}
      {validation && validation.warnings > 0 && (
        <Badge
          testId="warning-count"
          tone="warning"
          tooltip={problemList(validation, "warning")}
          onClick={openProblems}
        >
          ⚠ {validation.warnings}
        </Badge>
      )}
      {props.variableWarning && props.variableWarning.count > 0 && (
        <Badge testId="variable-warning" tone="warning" tooltip={props.variableWarning.text}>
          ⚠ {props.variableWarning.count}
        </Badge>
      )}
      {/* After the problem badges, so that they stay in place when switching views. */}
      {props.checking && (
        <span data-testid="checking" className="inline-flex items-center gap-1.5 text-2xs whitespace-nowrap text-muted-foreground">
          <span className="size-2.25 animate-spin rounded-full border-2 border-current border-r-transparent motion-reduce:animate-none" />
          Checking…
        </span>
      )}
      <span className="flex-1" />
      {props.children}
    </div>
  );
}

/** The line below the file bar when a change, a save or a run could not be done. */
export function EditError(props: { message: string; onDismiss: () => void }) {
  return (
    <div role="alert" className="flex shrink-0 items-start gap-2 border-b border-border bg-danger-soft px-4 py-1.5 text-xs text-status-failed">
      <span>✖</span>
      <span className="min-w-0 break-words">{props.message}</span>
      <CloseButton size="row" label="Dismiss" className="ml-auto" onClick={props.onDismiss} />
    </div>
  );
}

/**
 * Why Run has nothing to start yet (mockup E39), or null when it can start: the server has not
 * checked the file yet, or the file has errors and is not shown as a graph.
 */
export function runBlocked(kind: GraphKind, validation: Validation | null, runnable: boolean): string | null {
  if (runnable) return null;
  if (!validation) return `available once the ${kind} has loaded`;
  const first = validation.problems.find((p) => p.severity === "error");
  const count = `${validation.errors} ${validation.errors === 1 ? "error" : "errors"}`;
  return `fix the errors in this ${kind} first\n${count}${first?.line ? ` · line ${first.line}` : ""}`;
}

/**
 * Run (F5) with the arrow for other values, or Cancel while a run is on its way (mockup E8).
 * With blocked, the reason there is nothing to start yet (mockup E39): both stay focusable
 * (aria-disabled) and name the reason in their tooltip.
 */
export function RunButtons(props: { running: boolean; blocked?: string | null; onRun: (dialog: boolean) => void; onCancel: () => void }) {
  const blocked = props.blocked ?? null;
  return props.running ? (
    <Button kind="danger" icon={<StopIcon width={14} height={14} />} tooltip="Cancel the run" keys={keyHint("cancelRun")} onClick={props.onCancel}>
      Cancel
    </Button>
  ) : (
    <span className="inline-flex">
      <RunButton split tooltip={blocked ? `Run: ${blocked}` : "Run"} disabled={!!blocked} onRun={() => props.onRun(false)} />
      <IconButton
        size={30}
        framed
        label="Run with other values"
        tooltip={`Run with other values…${blocked ? `: ${blocked}` : ""}`}
        keys={keyHint("runDialog")}
        blocked={!!blocked}
        onClick={() => props.onRun(true)}
        className="rounded-l-none border-l-0 text-muted-foreground"
      >
        <ChevronIcon open width={14} height={14} />
      </IconButton>
    </span>
  );
}

/**
 * Run (F5): of a workflow or pipeline left of the arrow for other values (split, RunButtons), of a
 * test file or a trigger on its own (mockup E48). Disabled stays focusable (aria-disabled) and
 * names the reason in the tooltip; while a test runs, "Running…" with a spinner.
 */
export function RunButton(props: { tooltip: string; disabled?: boolean; running?: boolean; split?: boolean; onRun: () => void }) {
  return (
    <Button
      tooltip={props.tooltip}
      keys={keyHint("run")}
      blocked={props.disabled}
      busy={props.running}
      onClick={props.onRun}
      icon={<PlayIcon width={14} height={14} className={props.disabled ? "text-muted-foreground" : "text-status-success"} />}
      className={props.split ? "rounded-r-none" : ""}
    >
      {props.running ? "Running…" : "Run"}
    </Button>
  );
}

/** Starts the target of the saved trigger (Run of a trigger, F5). */
export function runTarget(path: string, onToast: (toast: Toast) => void) {
  void runTriggerTarget(path).then(
    (r) => onToast({ text: `Started a run of ${r.target.split("/").pop()}`, detail: "open the target to follow it", status: "ok" }),
    (e: Error) => onToast({ text: "Could not start the target", detail: e.message, status: "error" }),
  );
}

/** Undo, Redo and Save of a file edited in the editor. */
export function EditButtons(props: { canUndo: boolean; canRedo: boolean; dirty: boolean; onUndo: () => void; onRedo: () => void; onSave: () => void }) {
  return (
    <>
      <div className="inline-flex gap-1">
        <IconButton size={30} framed label="Undo" keys={keyHint("undo")} disabled={!props.canUndo} onClick={props.onUndo}>
          <UndoIcon width={14} height={14} />
        </IconButton>
        <IconButton size={30} framed label="Redo" keys={keyHint("redo")} disabled={!props.canRedo} onClick={props.onRedo}>
          <RedoIcon width={14} height={14} />
        </IconButton>
      </div>
      <Button kind="primary" icon={<SaveIcon width={14} height={14} />} tooltip="Save" keys={keyHint("save")} disabled={!props.dirty} onClick={props.onSave}>
        Save
      </Button>
    </>
  );
}
