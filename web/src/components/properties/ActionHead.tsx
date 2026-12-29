import { compositeFile, compositeSource, isComposite, tileColor, type Descriptor } from "../../catalog";
import { openFile } from "../../reference";
import { keyHint } from "../../shortcuts";
import type { Action } from "../../workflow";
import { ActionIcon, EyeIcon, PlugIcon } from "../Icons";
import type { PropertiesProps } from "./types";
import { Head } from "../FormHead";
import { Button, TextButton } from "../ui/Button";

/**
 * The head of the properties of an action: tile, label and type with help, hints for inner steps and composite
 * actions, the description of the type or why a step of a plugin cannot be used (S52b2), and "Preview data".
 */
export function ActionHead(props: PropertiesProps & { action: Action; d?: Descriptor; pipeline: boolean; blocked: { name: string; title: string } | null }) {
  const { action, d, pipeline, blocked } = props;
  return (
    <>
      <Head
        panel
        icon={<ActionIcon type={action.type} known={!!d} />}
        tile={d ? { background: tileColor(d), color: "var(--rn-tiefe-0)" } : { background: "var(--rn-tiefe-300)", color: "var(--rn-tiefe-800)" }}
        name={d?.label ?? (blocked ? `${pipeline ? "Transform" : "Action"} of plugin ${blocked.name}` : `Unknown ${pipeline ? "transform" : "action"} type`)}
        kind={action.type}
        help={d && props.onHelp && { of: action.type, open: () => props.onHelp!(action.id) }}
      />
      {props.innerOf && (
        <p data-testid="inner-hint" className="mx-4 mt-0 mb-2 text-2xs text-muted-foreground">
          Inner step of <b className="text-foreground">{props.innerOf}</b> in the run; the fields are those of the file, the values of the run are in the tab “Data”.
        </p>
      )}
      {d && isComposite(action.type) && (
        <p data-testid="composite-hint" className="mx-4 mt-0 mb-2 text-2xs text-muted-foreground">
          Composite action {d.plugin ? `of plugin ${compositeSource(d)}` : "of this project"} ·{" "}
          <TextButton onClick={() => openFile(compositeFile(action.type))}>Open definition</TextButton>{" "}
          <kbd className="font-mono text-2xs">{keyHint("openDefinition")}</kbd>
        </p>
      )}
      {!d && blocked ? (
        <div role="alert" className="mx-4 mt-1 mb-3 flex gap-2 rounded-md bg-danger-soft px-3 py-2.5 text-xs">
          <span className="font-bold text-status-failed">✖</span>
          <div className="min-w-0">
            <b className="block">{blocked.title}</b>
            <span className="text-2xs text-muted-foreground">The step cannot run, and its fields are shown once the plugin can be used. Until then, edit them in YAML.</span>
            {props.onOpenPlugin && (
              <Button small kind="primary" icon={<PlugIcon width={12} height={12} />} className="mt-2" onClick={() => props.onOpenPlugin!(blocked.name)}>
                Open plugin {blocked.name}
              </Button>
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
          <Button icon={<EyeIcon width={14} height={14} />} onClick={() => props.onPreview!(action.id)}>
            Preview data
          </Button>
          <p className="mt-1 mb-0 text-2xs text-muted-foreground">
            Runs the pipeline up to <b>{action.id}</b> with the first records of its inputs; nothing is written
          </p>
        </div>
      )}
    </>
  );
}
