import type { GraphKind, Validation } from "../../workflow";
import { CodeIcon, FileIcon, LockIcon, ReloadIcon } from "../Icons";
import { SmallButton } from "./controls";

/** Shown instead of the canvas when the file cannot be read as a workflow. */
export function NotAGraph(props: { path: string; kind: GraphKind; validation: Validation; onShowYAML: (line: number) => void }) {
  const first = props.validation.problems.find((p) => p.severity === "error");
  const line = first?.line ?? 1;
  return (
    <div className="runnel-canvas grid flex-1 place-items-center p-8" role="alert">
      <div className="max-w-110 rounded-xl border border-border bg-card px-7 py-6 text-center shadow-md">
        <span className="inline-grid size-10 place-items-center rounded-full bg-danger-soft text-lg font-bold text-destructive">
          ✖
        </span>
        <h2 className="mt-3 mb-1 text-md font-semibold">This {props.kind} cannot be shown as a graph</h2>
        <p className="mt-0 mb-3 text-muted-foreground">The file has errors. Fix them in the YAML view; your changes are kept.</p>
        {first && (
          <pre className="mt-0 mb-4 rounded-md bg-muted px-2.5 py-2 text-left text-xs whitespace-pre-wrap">
            {props.path}
            {first.line ? `:${first.line}:${first.column ?? 1}` : ""}
            {"\n"}
            {first.message}
          </pre>
        )}
        <SmallButton onClick={() => props.onShowYAML(line)}>
          <CodeIcon width={14} height={14} />
          Show YAML at line {line}
        </SmallButton>
      </div>
    </div>
  );
}

/**
 * Why a file is not shown: it no longer exists (404), it is binary (415: by its extension
 * or its content, R8) or it could not be loaded.
 */
export function FileNotice(props: { path: string; code?: number; message: string; onReloadExplorer: () => void }) {
  const { path } = props;
  if (props.code === 415) {
    return (
      <div className="grid flex-1 place-items-center p-8" role="status" data-testid="binary-notice">
        <div className="max-w-105 text-center">
          <span className="inline-grid size-10 place-items-center rounded-full bg-secondary text-muted-foreground">
            <FileIcon width={18} height={18} />
          </span>
          <h2 className="mt-4 mb-1 text-md font-semibold">Binary file – cannot be shown</h2>
          <p className="mt-0 mb-4 text-muted-foreground">
            <code className="text-xs">{path}</code> is a binary file, e.g. a program, an archive or a database. Open it in the program it belongs to.
          </p>
        </div>
      </div>
    );
  }
  const notFound = props.code === 404;
  return (
    <div className="grid flex-1 place-items-center p-8" role="alert">
      <div className="max-w-105 text-center">
        <span className="inline-grid size-10 place-items-center rounded-full bg-danger-soft text-lg font-bold text-destructive">
          ✖
        </span>
        <h2 className="mt-4 mb-1 text-md font-semibold">{notFound ? "File not found" : "File could not be loaded"}</h2>
        <p className="mt-0 mb-4 text-muted-foreground">
          <code className="text-xs">{path}</code>{" "}
          {notFound
            ? "no longer exists. It may have been renamed or deleted outside the editor."
            : `could not be loaded: ${props.message}`}
        </p>
        <SmallButton onClick={props.onReloadExplorer}>
          <ReloadIcon width={14} height={14} />
          Reload explorer
        </SmallButton>
      </div>
    </div>
  );
}

/**
 * A composite action of a plugin opens read only (S129c, mockup E44a state plugin): a change
 * would take the approval of the plugin back. "Open plugin" opens its <name>.plugin.yaml.
 */
export function PluginBlockNotice(props: { plugin: string; version?: string; onOpenPlugin: () => void }) {
  return (
    <div data-testid="plugin-block-notice" className="flex shrink-0 items-center gap-2 border-b border-border bg-muted px-4 py-1.5 text-xs text-muted-foreground">
      <LockIcon width={14} height={14} className="shrink-0" />
      <span>
        From plugin <b className="text-foreground">{props.plugin}</b>
        {props.version && ` ${props.version}`} – read only. A change would take the approval of the plugin back.
      </span>
      <span className="flex-1" />
      <button type="button" onClick={props.onOpenPlugin} className="shrink-0 cursor-pointer border-0 bg-transparent p-0 text-xs text-primary underline">
        Open plugin
      </button>
    </div>
  );
}
