import { openFile } from "../../reference";
import type { RunView } from "../../run";
import { ago } from "../SecretField";
import { CloseIcon } from "../Icons";

/**
 * The bar above the canvas of a pipeline that shows the run of a mapping (mockup S56b, state inner): the run and
 * the pipeline of the caller, the mapping and "Close run".
 */
export function MappingBar(props: { run: RunView; onOpenRuns: (path: string) => void; onClose: () => void }) {
  const m = props.run.history?.mapping;
  if (!m) return null;
  const linkButton = "cursor-pointer border-0 bg-transparent p-0 font-mono text-xs text-primary underline underline-offset-2";
  return (
    <div data-testid="mapping-bar" className="flex min-h-10 shrink-0 items-center gap-2.5 border-b border-border bg-accent px-4 py-1.5 text-xs whitespace-nowrap">
      <span className="font-bold text-primary">i</span>
      <span className="min-w-0 truncate">
        Run{" "}
        <button type="button" title="Open the runs of the pipeline" onClick={() => props.onOpenRuns(m.path)} className={linkButton}>
          {m.run.slice(0, 12)}
        </button>{" "}
        of{" "}
        <button type="button" title="Open the pipeline" onClick={() => openFile(m.path)} className={linkButton}>
          {m.path.split("/").pop()}
        </button>
        {" · mapping "}
        <b className="font-mono">{m.action}</b>
        {[props.run.environment, ago(new Date(props.run.started).toISOString())].filter(Boolean).map((t) => ` · ${t}`)}
      </span>
      <span className="flex-1" />
      <button
        type="button"
        onClick={props.onClose}
        className="flex h-6 cursor-pointer items-center gap-1 rounded-md border-0 bg-transparent px-2 text-xs text-muted-foreground hover:bg-background hover:text-foreground"
      >
        <CloseIcon width={12} height={12} />
        Close run
      </button>
    </div>
  );
}
