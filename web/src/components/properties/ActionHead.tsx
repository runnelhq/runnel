import { compositeFile, compositeSource, isComposite, tileColor, type Descriptor } from "../../catalog";
import { openFile } from "../../reference";
import { keyHint } from "../../shortcuts";
import type { Action } from "../../workflow";
import { ActionIcon, EyeIcon, PlugIcon } from "../Icons";
import type { PropertiesProps } from "./types";

/**
 * The head of the properties of an action: tile, label and type with help, hints for inner steps and composite
 * actions, the description of the type or why a step of a plugin cannot be used (S52b2), and "Preview data".
 */
export function ActionHead(props: PropertiesProps & { action: Action; d?: Descriptor; pipeline: boolean; blocked: { name: string; title: string } | null }) {
  const { action, d, pipeline, blocked } = props;
  return (
    <>
      <div className="flex items-center gap-2.5 px-4 pt-3.5 pb-1.5">
        <span
          className="grid size-8 shrink-0 place-items-center rounded-md"
          style={d ? { background: tileColor(d), color: "var(--rn-tiefe-0)" } : { background: "var(--rn-tiefe-300)", color: "var(--rn-tiefe-800)" }}
        >
          <ActionIcon type={action.type} known={!!d} />
        </span>
        <div className="min-w-0">
          <h3 className="m-0 text-base leading-tight font-semibold">
            {d?.label ?? (blocked ? `${pipeline ? "Transform" : "Action"} of plugin ${blocked.name}` : `Unknown ${pipeline ? "transform" : "action"} type`)}
          </h3>
          <div className="flex items-center gap-1 font-mono text-2xs text-muted-foreground">
            {action.type}
            {d && props.onHelp && (
              <button
                type="button"
                aria-label={`Help for ${action.type}`}
                title={`Open help (${keyHint("help")})`}
                onClick={() => props.onHelp!(action.id)}
                className="grid size-5 cursor-pointer place-items-center rounded-full border border-border bg-transparent font-sans text-xs leading-none font-semibold text-muted-foreground hover:bg-accent hover:text-accent-foreground"
              >
                ?
              </button>
            )}
          </div>
        </div>
      </div>
      {props.innerOf && (
        <p data-testid="inner-hint" className="mx-4 mt-0 mb-2 text-2xs text-muted-foreground">
          Inner step of <b className="text-foreground">{props.innerOf}</b> in the run; the fields are those of the file, the values of the run are in the tab “Data”.
        </p>
      )}
      {d && isComposite(action.type) && (
        <p data-testid="composite-hint" className="mx-4 mt-0 mb-2 text-2xs text-muted-foreground">
          Composite action {d.plugin ? `of plugin ${compositeSource(d)}` : "of this project"} ·{" "}
          <button
            type="button"
            onClick={() => openFile(compositeFile(action.type))}
            className="cursor-pointer border-0 bg-transparent p-0 text-primary underline underline-offset-2"
          >
            Open definition
          </button>{" "}
          <kbd className="font-mono text-[10px]">{keyHint("openDefinition")}</kbd>
        </p>
      )}
      {!d && blocked ? (
        <div role="alert" className="mx-4 mt-1 mb-3 flex gap-2 rounded-md bg-danger-soft px-3 py-2.5 text-xs">
          <span className="font-bold text-destructive">✖</span>
          <div className="min-w-0">
            <b className="block">{blocked.title}</b>
            <span className="text-2xs text-muted-foreground">The step cannot run, and its fields are shown once the plugin can be used. Until then, edit them in YAML.</span>
            {props.onOpenPlugin && (
              <button
                type="button"
                onClick={() => props.onOpenPlugin!(blocked.name)}
                className="mt-2 flex h-6 cursor-pointer items-center gap-1.5 rounded-md border border-primary bg-primary px-2 text-2xs font-medium text-primary-foreground"
              >
                <PlugIcon width={12} height={12} />
                Open plugin {blocked.name}
              </button>
            )}
          </div>
        </div>
      ) : (
        <p className="mx-4 mt-0 mb-2 text-xs text-muted-foreground">
          {d ? d.description : "This type is not known to this version of Runnel. Change its configuration in the YAML view."}
        </p>
      )}
      {pipeline && d && props.onPreview && (
        <div className="mx-4 mb-3">
          <button
            type="button"
            onClick={() => props.onPreview!(action.id)}
            className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border border-input bg-background px-2.5 text-xs font-medium hover:bg-muted"
          >
            <EyeIcon width={14} height={14} />
            Preview data
          </button>
          <p className="mt-1 mb-0 text-2xs text-muted-foreground">
            Runs the pipeline up to <b>{action.id}</b> with the first records of its inputs; nothing is written
          </p>
        </div>
      )}
    </>
  );
}
