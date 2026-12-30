import { openFile } from "../../reference";
import type { RunView } from "../../run";
import { ago } from "../SecretField";
import { CloseIcon } from "../Icons";
import { Button, TextButton } from "../ui/Button";

/**
 * The bar above the canvas of a pipeline that shows the run of a mapping (mockup S56b, state inner): the run and
 * the pipeline of the caller, the mapping and "Close run".
 */
export function MappingBar(props: { run: RunView; onOpenRuns: (path: string) => void; onClose: () => void }) {
  const m = props.run.history?.mapping;
  if (!m) return null;
  return (
    <div data-testid="mapping-bar" className="flex min-h-10 shrink-0 items-center gap-2.5 border-b border-border bg-accent px-4 py-1.5 text-xs whitespace-nowrap">
      <span className="font-bold text-primary">i</span>
      <span className="min-w-0 truncate">
        Run{" "}
        <TextButton mono tooltip="Open the runs of the pipeline" onClick={() => props.onOpenRuns(m.path)}>
          {m.run.slice(0, 12)}
        </TextButton>{" "}
        of{" "}
        <TextButton mono tooltip="Open the pipeline" onClick={() => openFile(m.path)}>
          {m.path.split("/").pop()}
        </TextButton>
        {" · mapping "}
        <b className="font-mono">{m.action}</b>
        {[props.run.environment, ago(new Date(props.run.started).toISOString())].filter(Boolean).map((t) => ` · ${t}`)}
      </span>
      <span className="flex-1" />
      <Button small kind="ghost" icon={<CloseIcon width={12} height={12} />} onClick={props.onClose}>
        Close run
      </Button>
    </div>
  );
}
