import { tabName } from "../../files";
import { openStep, useCallers, type MappingOrigin } from "../../mapping";
import { plural } from "../../stepdata";
import { BackIcon } from "../Icons";

/**
 * The bar above the canvas of a pipeline opened from a mapping (mockup S56b, state open): back to the mapping in the
 * calling pipeline, and how many mappings run this pipeline.
 */
export function OriginBar(props: { path: string; origin: MappingOrigin }) {
  const { origin } = props;
  const callers = useCallers(props.path);
  return (
    <div
      data-testid="origin-bar"
      className="flex min-h-9 shrink-0 items-center gap-2.5 border-b border-border bg-muted px-4 text-xs whitespace-nowrap text-muted-foreground"
    >
      <BackIcon width={14} height={14} />
      <button
        type="button"
        title="Back to the mapping"
        onClick={() => openStep(origin.path, origin.action)}
        className="cursor-pointer border-0 bg-transparent p-0 text-xs text-primary underline underline-offset-2"
      >
        {tabName(origin.path)}
      </button>
      <span>›</span>
      <b className="font-mono text-foreground">{origin.action}</b>
      <span>· opened from this mapping</span>
      <span className="flex-1" />
      {callers && <span>Used by {plural(callers.length, "mapping")}</span>}
    </div>
  );
}
