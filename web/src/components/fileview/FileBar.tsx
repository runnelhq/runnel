import type { ReactNode } from "react";
import { keyHint } from "../../shortcuts";
import { fullPath, kindLabel, kindOf } from "../../files";
import { runTriggerTarget } from "../../forms";
import type { GraphKind, Validation } from "../../workflow";
import { ChevronIcon, FlaskIcon, LockIcon, PlayIcon, RedoIcon, SaveIcon, StopIcon, UndoIcon } from "../Icons";
import { Badge, CopyPath, IconButton } from "./controls";
import type { Toast } from "./types";

const problemList = (v: Validation, severity: "error" | "warning") =>
  v.problems
    .filter((p) => p.severity === severity)
    .map((p) => (p.line ? `${p.line}:${p.column ?? 1} ${p.message}` : p.message))
    .join("\n");

/**
 * The file bar above a file: name and path, kind, problem badges and "Checking…", then the buttons of
 * the file (children) and "Copy path".
 */
export function FileBar(props: {
  path: string;
  projectDir: string | null;
  /**
   * Workflows have the compact file bar of mockups E7/E8 in every view, with or without the
   * properties panel, so that nothing moves when switching between canvas and YAML: the
   * name with the path in its tooltip, "Copy path" as a symbol next to it, no kind badge.
   */
  compact: boolean;
  /** With the help beside a connection, the file bar keeps only the name (mockup E15f). */
  narrow: boolean;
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
  children: ReactNode;
}) {
  const { path, compact, narrow, validation, openProblems } = props;
  const slash = path.lastIndexOf("/");
  return (
    <div className="flex h-10 shrink-0 items-center gap-3 border-b border-border px-4">
      <span className="font-mono text-xs whitespace-nowrap text-muted-foreground" data-testid="crumbs" title={path}>
        {slash >= 0 && !compact && !narrow && `${path.slice(0, slash).split("/").join(" / ")} / `}
        <b className="font-medium text-foreground">{path.slice(slash + 1)}</b>
      </span>
      {compact ? (
        <CopyPath path={props.projectDir ? fullPath(props.projectDir, path) : path} compact />
      ) : (
        !narrow && (
          <Badge testId="kind">
            {kindOf(path) === "test" && <FlaskIcon width={12} height={12} />}
            {kindLabel[kindOf(path)]}
          </Badge>
        )
      )}
      {props.typeName && (
        <Badge testId="type-name" title={props.readOnly ? "Type for workflows" : "Type for workflows of this project"}>
          <span className="font-mono">{props.typeName}</span>
        </Badge>
      )}
      {(!props.editsText || props.readOnly) && (
        <Badge testId="read-only" title={props.readOnly ?? "This file can be changed in your text editor"}>
          <LockIcon width={12} height={12} />
          Read-only
        </Badge>
      )}
      {validation && validation.errors > 0 && (
        <Badge
          testId="error-count"
          tone="error"
          title={problemList(validation, "error")}
          onClick={openProblems}
        >
          ✖ {validation.errors}
        </Badge>
      )}
      {validation && validation.warnings > 0 && (
        <Badge
          testId="warning-count"
          tone="warning"
          title={problemList(validation, "warning")}
          onClick={openProblems}
        >
          ⚠ {validation.warnings}
        </Badge>
      )}
      {props.variableWarning && props.variableWarning.count > 0 && (
        <Badge testId="variable-warning" tone="warning" title={props.variableWarning.text}>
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
      {!compact && <CopyPath path={props.projectDir ? fullPath(props.projectDir, path) : path} />}
    </div>
  );
}

/** The line below the file bar when a change, a save or a run could not be done. */
export function EditError(props: { message: string; onDismiss: () => void }) {
  return (
    <div role="alert" className="flex shrink-0 items-center gap-3 border-b border-border bg-danger-soft px-4 py-1.5 text-xs text-destructive">
      ✖ {props.message}
      <button type="button" className="ml-auto cursor-pointer border-0 bg-transparent text-xs text-muted-foreground" onClick={props.onDismiss}>
        Dismiss
      </button>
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
    <button
      type="button"
      title={`Cancel the run (${keyHint("cancelRun")})`}
      onClick={props.onCancel}
      className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-destructive bg-background px-2.5 text-xs font-medium text-destructive hover:bg-danger-soft"
    >
      <StopIcon width={14} height={14} />
      Cancel
    </button>
  ) : (
    <span className="inline-flex">
      <button
        type="button"
        title={blocked ? `Run (F5) · ${blocked}` : "Run (F5)"}
        aria-disabled={blocked ? true : undefined}
        onClick={() => !blocked && props.onRun(false)}
        className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-l-md border border-input bg-background px-2.5 text-xs font-medium hover:bg-muted aria-disabled:cursor-default aria-disabled:opacity-50"
      >
        <span className={blocked ? "text-muted-foreground" : "text-status-success"}>
          <PlayIcon width={14} height={14} />
        </span>
        Run
      </button>
      <button
        type="button"
        title={blocked ? `Run with other values… (Shift+F5) · ${blocked}` : "Run with other values… (Shift+F5)"}
        aria-label="Run with other values"
        aria-disabled={blocked ? true : undefined}
        onClick={() => !blocked && props.onRun(true)}
        className="inline-grid h-7 w-7 cursor-pointer place-items-center rounded-r-md border border-l-0 border-input bg-background text-muted-foreground hover:bg-muted hover:text-foreground aria-disabled:cursor-default aria-disabled:opacity-50 aria-disabled:hover:text-muted-foreground"
      >
        <ChevronIcon open width={14} height={14} />
      </button>
    </span>
  );
}

/** "Run test" (F5) of a test file (mockup E46a); it runs the saved file, saving changes first. */
export function RunTestButton(props: { running: boolean; dirty: boolean; onRun: () => void }) {
  return (
    <button
      type="button"
      title={props.running ? "The test is running" : props.dirty ? "Saves the file and runs the test (F5)" : "Runs the test (F5)"}
      aria-disabled={props.running ? true : undefined}
      onClick={() => !props.running && props.onRun()}
      className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2.5 text-xs font-medium hover:bg-muted aria-disabled:cursor-default aria-disabled:opacity-50"
    >
      <span className="text-status-success">
        <PlayIcon width={14} height={14} />
      </span>
      Run test
      <kbd className="font-mono text-[10px] opacity-75">F5</kbd>
    </button>
  );
}

/** "Run target now" of a trigger: starts the target of the saved trigger. */
export function RunTargetButton(props: { path: string; dirty: boolean; onToast: (toast: Toast) => void }) {
  return (
    <button
      type="button"
      title={props.dirty ? "Starts the target of the saved trigger, with its environment and parameters" : "Starts the target with the environment and parameters of the trigger"}
      onClick={() =>
        void runTriggerTarget(props.path).then(
          (r) => props.onToast({ text: `Started a run of ${r.target.split("/").pop()}`, detail: "open the target to follow it", status: "ok" }),
          (e: Error) => props.onToast({ text: "Could not start the target", detail: e.message, status: "error" }),
        )
      }
      className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2.5 text-xs font-medium hover:bg-muted"
    >
      <span className="text-status-success">
        <PlayIcon width={14} height={14} />
      </span>
      Run target now
    </button>
  );
}

/** Undo, Redo and Save of a file edited in the editor. */
export function EditButtons(props: { canUndo: boolean; canRedo: boolean; dirty: boolean; onUndo: () => void; onRedo: () => void; onSave: () => void }) {
  return (
    <>
      <div className="inline-flex gap-1">
        <IconButton title={`Undo (${keyHint("undo")})`} disabled={!props.canUndo} onClick={props.onUndo}>
          <UndoIcon width={14} height={14} />
        </IconButton>
        <IconButton title={`Redo (${keyHint("redo")})`} disabled={!props.canRedo} onClick={props.onRedo}>
          <RedoIcon width={14} height={14} />
        </IconButton>
      </div>
      <button
        type="button"
        title={`Save (${keyHint("save")})`}
        disabled={!props.dirty}
        onClick={props.onSave}
        className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-primary bg-primary px-2.5 text-xs font-medium text-primary-foreground disabled:cursor-default disabled:opacity-50"
      >
        <SaveIcon width={14} height={14} />
        Save
      </button>
    </>
  );
}
